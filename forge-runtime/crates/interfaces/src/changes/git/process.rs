//! Bound the entire Git exchange, including pipe I/O. A warning can mean
//! Git skipped a path despite exiting successfully. Never expose its text.
use super::{FAILED, LIMIT, MAX_PATCH};
use nix::{
    fcntl::{FcntlArg, OFlag, fcntl},
    sys::signal::{Signal, killpg},
    unistd::Pid,
};
use std::{
    io::{ErrorKind, Read, Write},
    os::{fd::AsFd, unix::process::CommandExt},
    process::{Child, ChildStdin, Command, Stdio},
    thread,
    time::{Duration, Instant},
};

const TIMEOUT: Duration = Duration::from_secs(60);

pub(super) fn silent(command: Command, input: &[u8]) -> Result<(), &'static str> {
    let (code, bytes) = run(command, input)?;
    (code == 0 && bytes.is_empty()).then_some(()).ok_or(FAILED)
}

pub(super) fn run(command: Command, input: &[u8]) -> Result<(i32, Vec<u8>), &'static str> {
    capture(command, input, TIMEOUT)
}

fn capture(
    mut command: Command,
    input: &[u8],
    timeout: Duration,
) -> Result<(i32, Vec<u8>), &'static str> {
    let mut child = command
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .process_group(0)
        .spawn()
        .map_err(|_| FAILED)?;
    let result = collect(&mut child, input, Instant::now() + timeout);
    if result.is_err() && child.try_wait().is_ok_and(|s| s.is_none()) {
        if let Ok(id) = i32::try_from(child.id()) {
            let _ = killpg(Pid::from_raw(id), Signal::SIGKILL);
        }
        let _ = child.kill();
        let _ = child.wait();
    }
    result
}

fn nonblocking(fd: &impl AsFd) -> Result<(), &'static str> {
    fcntl(fd, FcntlArg::F_SETFL(OFlag::O_NONBLOCK))
        .map(|_| ())
        .map_err(|_| FAILED)
}

fn collect(
    child: &mut Child,
    mut input: &[u8],
    deadline: Instant,
) -> Result<(i32, Vec<u8>), &'static str> {
    let mut stdin = child.stdin.take();
    let stdout = child.stdout.take().ok_or(FAILED)?;
    let mut stderr = child.stderr.take().ok_or(FAILED)?;
    nonblocking(stdin.as_ref().ok_or(FAILED)?)?;
    nonblocking(&stdout)?;
    nonblocking(&stderr)?;
    let mut output = stdout.take(MAX_PATCH as u64 + 1);
    let mut bytes = Vec::new();
    while Instant::now() < deadline {
        let before = (input.len(), bytes.len());
        feed(&mut stdin, &mut input)?;
        let quiet = match stderr.read(&mut [0]) {
            Ok(0) => true,
            Err(e) if e.kind() == ErrorKind::WouldBlock => false,
            _ => return Err(FAILED),
        };
        let eof = match output.read_to_end(&mut bytes) {
            Ok(_) if output.limit() == 0 => return Err(LIMIT),
            Ok(_) => true,
            Err(e) if e.kind() == ErrorKind::WouldBlock => false,
            Err(_) => return Err(FAILED),
        };
        if quiet
            && eof
            && let Some(status) = child.try_wait().map_err(|_| FAILED)?
        {
            if !input.is_empty() {
                return Err(FAILED);
            }
            return Ok((status.code().ok_or(FAILED)?, bytes));
        }
        if before == (input.len(), bytes.len()) {
            thread::sleep(Duration::from_millis(2));
        }
    }
    Err("changes_git_timeout")
}

fn feed(pipe: &mut Option<ChildStdin>, input: &mut &[u8]) -> Result<(), &'static str> {
    if !input.is_empty() {
        match pipe.as_mut().ok_or(FAILED)?.write(input) {
            Ok(0) => return Err(FAILED),
            Ok(n) => *input = &input[n..],
            Err(e) if e.kind() == ErrorKind::WouldBlock => (),
            Err(_) => return Err(FAILED),
        }
    }
    if input.is_empty() {
        *pipe = None;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn shell(script: &str) -> Command {
        let mut command = Command::new("/bin/sh");
        command.env_clear().args(["-c", script]);
        command
    }

    #[test]
    fn blocked_input_has_the_same_deadline_as_the_child() {
        let result = capture(
            shell("exec /bin/sleep 30"),
            &vec![0; MAX_PATCH],
            Duration::from_millis(80),
        );
        assert_eq!(result, Err("changes_git_timeout"));
    }

    #[test]
    fn warnings_nonzero_exit_and_oversized_output_fail_closed() {
        assert_eq!(silent(shell("echo warning >&2"), &[]), Err(FAILED));
        assert_eq!(silent(shell("exit 1"), &[]), Err(FAILED));
        assert_eq!(run(shell("exec cat /dev/zero"), &[]), Err(LIMIT));
    }
}
