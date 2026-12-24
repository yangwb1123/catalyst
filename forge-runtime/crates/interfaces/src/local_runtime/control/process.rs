use super::{Control, Error, Input, Result, Service, admission, wire};
use crate::runtime_domain::Cancellation;
use std::{
    io::{self, BufRead, BufReader, Read},
    path::Path,
    process::{Child, Command, ExitCode, Stdio},
    sync::mpsc,
    thread,
    time::Duration,
};

// The child gets a dedicated pair of pipes. Neither the client handles nor
// prompt text, keys or user-controlled execution flags go into its argv.
pub(super) fn launch(service: &Service, config: &Control, line: &[u8]) -> Result<Vec<u8>> {
    let (db, root) = service.paths()?;
    let state = db.parent().ok_or(Error::Unavailable)?;
    // During an atomic package upgrade the installed path may disappear
    // or point at a different build. On Linux invoke this exact process
    // image, including for clients connected before the rename.
    #[cfg(target_os = "linux")]
    let mut command = Command::new("/proc/self/exe");
    #[cfg(not(target_os = "linux"))]
    let mut command = Command::new(std::env::current_exe().map_err(|_| Error::Unavailable)?);
    command
        .arg("--state-dir")
        .arg(state)
        .arg("-C")
        .arg(root)
        .args(["runtime", "worker", "--control"])
        .env("TOKIO_WORKER_THREADS", "2")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    if let Some(model) = &config.model {
        command.arg("--model").arg(model);
    }
    #[cfg(unix)]
    std::os::unix::process::CommandExt::process_group(&mut command, 0);
    let (sender, receiver) = mpsc::sync_channel(1);
    let line = line.to_owned();
    thread::Builder::new()
        .spawn(move || {
            if let Ok(mut child) = command.spawn() {
                let _ = sender.send(receipt(&mut child, &line));
                let _ = child.wait();
            }
        })
        .map_err(|_| Error::Unavailable)?;
    receiver
        .recv_timeout(Duration::from_secs(15))
        .map_err(|_| Error::Unavailable)?
}

fn receipt(child: &mut Child, line: &[u8]) -> Result<Vec<u8>> {
    let mut stdin = child.stdin.take().ok_or(Error::Unavailable)?;
    wire::emit(&mut stdin, line).map_err(|_| Error::Unavailable)?;
    drop(stdin);
    let stdout = child.stdout.take().ok_or(Error::Unavailable)?;
    let mut bytes = Vec::new();
    BufReader::new(stdout)
        .take(wire::OUTPUT_LIMIT as u64)
        .read_until(b'\n', &mut bytes)
        .map_err(|_| Error::Unavailable)?;
    if bytes.pop() != Some(b'\n') || !bytes.starts_with(b"{") {
        return Err(Error::Unavailable);
    }
    Ok(bytes)
}

fn receive(service: &Service, config: &Control, project: Option<&Path>) -> Result<Input> {
    let (_, root) = service.paths()?;
    if Some(root) != project {
        return Err(Error::Unavailable);
    }
    let line = wire::frame(&mut io::stdin().lock())
        .map_err(|_| Error::Unavailable)?
        .ok_or(Error::InvalidRequest)??;
    let input = Input::parse(&line)?;
    input.action(config)?;
    Ok(input)
}

pub(in crate::local_runtime) async fn worker(
    service: &Service,
    config: &Control,
    project: Option<&Path>,
) -> ExitCode {
    let input = match receive(service, config, project) {
        Ok(input) => input,
        Err(error) => {
            let _ = wire::failure(&mut io::stdout().lock(), None, error);
            return ExitCode::FAILURE;
        }
    };
    let admission = match admission::admit(service, config, &input) {
        Ok(ready) => ready,
        Err(error) => {
            let _ = wire::failure(&mut io::stdout().lock(), Some(&input.id), error);
            return ExitCode::FAILURE;
        }
    };
    // Once committed, the Run outlives even a lost acknowledgement.
    let _ = wire::emit(&mut io::stdout().lock(), &admission.bytes);
    if let Some((run, listener)) = admission.execution {
        let token = Cancellation::default();
        let mut task = Box::pin(run.execute(token.clone()));
        let result = tokio::select! {
            value = &mut task => value,
            () = listener.listen(token) => task.await,
        };
        if result.is_err() {
            return ExitCode::FAILURE;
        }
    }
    ExitCode::SUCCESS
}
