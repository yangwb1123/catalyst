//! Bound the live gate independently of the model tool's short command budget.
use super::Cancellation;
use nix::{
    fcntl::{FcntlArg, OFlag, fcntl},
    sys::signal::{Signal, killpg},
    unistd::Pid,
};
use std::{
    io::{ErrorKind, Read},
    os::unix::process::CommandExt,
    path::Path,
    process::{Child, ChildStdout, Command, ExitStatus, Stdio},
    thread,
    time::{Duration, Instant},
};

const MAX_OUTPUT: u64 = 1024 * 1024;
const TIMEOUT: Duration = Duration::from_secs(2 * 60 * 60);
const POLL: Duration = Duration::from_millis(25);

fn gate(root: &Path) -> Command {
    let mut command = Command::new("node");
    command
        .args(["harness/acceptance.mjs", "--json"])
        .current_dir(root)
        .env_clear();
    // No provider keys, Node startup options, Git overrides or untrusted
    // acceptance flags from this agent invocation.
    for key in [
        "PATH",
        "HOME",
        "USER",
        "LOGNAME",
        "TMPDIR",
        "LANG",
        "LC_ALL",
        "XDG_CACHE_HOME",
        "CARGO_HOME",
        "RUSTUP_HOME",
        "GOPATH",
        "GOCACHE",
        "GOMODCACHE",
        "GOROOT",
        "JAVA_HOME",
        "FORGE_SCA_DB",
    ] {
        if let Some(value) = std::env::var_os(key) {
            command.env(key, value);
        }
    }
    command.env("FORGE_ACCEPT_NO_CACHE", "1");
    command
}

type Captured = Result<(Option<i32>, Vec<u8>), &'static str>;

pub(super) fn run(root: &Path, cancel: &Cancellation) -> Captured {
    capture(gate(root), cancel, TIMEOUT)
}

fn capture(mut command: Command, cancel: &Cancellation, timeout: Duration) -> Captured {
    if cancel.is_cancelled() {
        return Err("cancelled");
    }
    let mut child = command
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .process_group(0)
        .spawn()
        .map_err(|_| "gate_spawn_failed")?;
    let mut exit = None;
    let result = collect(&mut child, &mut exit, cancel, timeout);
    // Once reaped, a numeric PID is no longer proof of group ownership.
    if exit.is_none() {
        if let Ok(id) = i32::try_from(child.id()) {
            let _ = killpg(Pid::from_raw(id), Signal::SIGKILL);
        }
        let _ = child.kill();
        let _ = child.wait();
    }
    result
}

fn collect(
    child: &mut Child,
    exit: &mut Option<ExitStatus>,
    cancel: &Cancellation,
    timeout: Duration,
) -> Captured {
    let deadline = Instant::now() + timeout;
    let mut pipe = child.stdout.take().ok_or("gate_capture_failed")?;
    fcntl(&pipe, FcntlArg::F_SETFL(OFlag::O_NONBLOCK)).map_err(|_| "gate_capture_failed")?;
    let mut bytes = Vec::new();
    let mut eof = false;
    loop {
        if cancel.is_cancelled() {
            return Err("cancelled");
        }
        if Instant::now() >= deadline {
            return Err("gate_timeout");
        }
        if !eof {
            eof = drain(&mut pipe, &mut bytes)?;
        }
        if exit.is_none() {
            *exit = child.try_wait().map_err(|_| "gate_wait_failed")?;
        }
        if let Some(status) = exit {
            if eof {
                return Ok((status.code(), bytes));
            }
            // A descendant may have retained stdout. Do not wait for the
            // full timeout or report a partial frame as successful.
            if !drain(&mut pipe, &mut bytes)? {
                return Err("gate_output_open");
            }
            return Ok((status.code(), bytes));
        }
        thread::sleep(POLL);
    }
}

fn drain(pipe: &mut ChildStdout, bytes: &mut Vec<u8>) -> Result<bool, &'static str> {
    let remaining = (MAX_OUTPUT + 1).saturating_sub(bytes.len() as u64);
    let result = pipe.take(remaining).read_to_end(bytes);
    if bytes.len() as u64 > MAX_OUTPUT {
        return Err("gate_output_limit");
    }
    match result {
        Ok(_) => Ok(true),
        Err(error) if error.kind() == ErrorKind::WouldBlock => Ok(false),
        Err(_) => Err("gate_capture_failed"),
    }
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
    fn timeout_stops_an_unfinished_process() {
        let result = capture(
            shell("exec /bin/sleep 30"),
            &Cancellation::default(),
            Duration::from_millis(80),
        );
        assert_eq!(result.unwrap_err(), "gate_timeout");
    }

    #[test]
    fn cancellation_before_spawn_does_not_execute_a_command() {
        let cancel = Cancellation::default();
        cancel.cancel();
        let result = capture(Command::new("not-an-executable"), &cancel, TIMEOUT);
        assert_eq!(result.unwrap_err(), "cancelled");
    }

    #[test]
    fn oversized_and_unclosed_outputs_are_never_accepted() {
        let cancel = Cancellation::default();
        let oversized = shell("exec head -c 1048577 /dev/zero");
        assert_eq!(
            capture(oversized, &cancel, TIMEOUT).unwrap_err(),
            "gate_output_limit"
        );
        let open = shell("/bin/sleep 2 & echo done");
        assert_eq!(
            capture(open, &cancel, TIMEOUT).unwrap_err(),
            "gate_output_open"
        );
    }
}
