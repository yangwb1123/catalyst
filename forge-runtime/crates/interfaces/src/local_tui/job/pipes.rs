use super::Event;
use nix::fcntl::{FcntlArg, OFlag, fcntl};
use serde_json::Value;
use std::{
    io::{ErrorKind, Read, Write},
    os::fd::AsFd,
    process::{Child, ChildStderr, ChildStdin, ChildStdout, ExitStatus},
    sync::mpsc::SyncSender,
};

// changes show can contain an 8 MiB patch escaped as six-byte JSON sequences.
const MAX_RECORD: usize = 64 * 1024 * 1024;
const MAX_ERROR: usize = 8192;
type Result<T> = std::result::Result<T, &'static str>;
type Sender = SyncSender<Event>;

pub(super) struct Pipes<'a> {
    stdin: Option<ChildStdin>,
    input: &'a [u8],
    stdout: Option<ChildStdout>,
    stderr: Option<ChildStderr>,
    rows: Rows,
    diagnostic: Vec<u8>,
}

impl<'a> Pipes<'a> {
    pub(super) fn open(child: &mut Child, input: &'a [u8]) -> Result<Self> {
        let stdout = child.stdout.take().ok_or("stdout_unavailable")?;
        let stderr = child.stderr.take().ok_or("stderr_unavailable")?;
        let stdin = child.stdin.take();
        nonblocking(&stdout)?;
        nonblocking(&stderr)?;
        if let Some(pipe) = &stdin {
            nonblocking(pipe)?;
        }
        Ok(Self {
            stdin,
            input,
            stdout: Some(stdout),
            stderr: Some(stderr),
            rows: Rows::default(),
            diagnostic: Vec::new(),
        })
    }

    pub(super) fn pump(&mut self, tx: &Sender) -> Result<bool> {
        let sent = self.feed()?;
        let mut buf = [0; 16 * 1024];
        let out = receive(&mut self.stdout, &mut buf)?;
        self.rows.push(&buf[..out], tx)?;
        let err = receive(&mut self.stderr, &mut buf)?;
        if self.diagnostic.len() + err > MAX_ERROR {
            return Err("child_diagnostic_too_large");
        }
        self.diagnostic.extend_from_slice(&buf[..err]);
        Ok(sent || out > 0 || err > 0)
    }

    fn feed(&mut self) -> Result<bool> {
        let Some(stdin) = &mut self.stdin else {
            return Ok(false);
        };
        match stdin.write(self.input) {
            Ok(0) => self.stdin = None,
            Ok(n) => {
                self.input = &self.input[n..];
                if self.input.is_empty() {
                    self.stdin = None;
                }
            }
            Err(e) if e.kind() == ErrorKind::BrokenPipe => self.stdin = None,
            Err(e) if e.kind() == ErrorKind::WouldBlock => return Ok(false),
            Err(e) if e.kind() == ErrorKind::Interrupted => return Ok(true),
            Err(_) => return Err("child_input_failed"),
        }
        Ok(true)
    }

    pub(super) fn drained(&self) -> bool {
        self.stdout.is_none() && self.stderr.is_none()
    }

    pub(super) fn finish(mut self, status: ExitStatus, tx: &Sender) -> Result<Event> {
        if !self.drained() {
            return Err("child_pipe_still_open");
        }
        if !self.rows.buffer.is_empty() {
            self.rows.emit(tx)?;
        }
        if status.success() && (!self.rows.sent || !self.input.is_empty()) {
            return Err("incomplete_child_exchange");
        }
        let error = if self.diagnostic.is_empty() && status.success() {
            None
        } else {
            Some(error_code(&self.diagnostic).unwrap_or_else(|| "command_failed".into()))
        };
        Ok(Event::End {
            code: status.code(),
            error,
        })
    }
}

fn nonblocking(fd: &impl AsFd) -> Result<()> {
    fcntl(fd, FcntlArg::F_SETFL(OFlag::O_NONBLOCK)).map_err(|_| "pipe_setup_failed")?;
    Ok(())
}

fn receive(pipe: &mut Option<impl Read>, buf: &mut [u8]) -> Result<usize> {
    let Some(reader) = pipe else { return Ok(0) };
    loop {
        match reader.read(buf) {
            Ok(0) => {
                *pipe = None;
                return Ok(0);
            }
            Ok(n) => return Ok(n),
            Err(e) if e.kind() == ErrorKind::WouldBlock => return Ok(0),
            Err(e) if e.kind() == ErrorKind::Interrupted => {}
            Err(_) => return Err("child_output_failed"),
        }
    }
}

fn error_code(raw: &[u8]) -> Option<String> {
    let error: Value = serde_json::from_slice(raw).ok()?;
    let code = match error["type"].as_str()? {
        "agent_failed" | "changes_failed" | "approvals_failed" => error["code"].as_str()?,
        "agent_stopped" => match error["status"].as_str()? {
            "cancelled" => "cancelled",
            "limit_exceeded" => "limit_exceeded",
            _ => "agent_failed",
        },
        _ => return None,
    };
    (!code.is_empty()
        && code.len() <= 96
        && code
            .bytes()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'_'))
    .then(|| code.to_owned())
}

#[derive(Default)]
struct Rows {
    buffer: Vec<u8>,
    sent: bool,
}

impl Rows {
    fn push(&mut self, data: &[u8], tx: &Sender) -> Result<()> {
        for part in data.split_inclusive(|b| *b == b'\n') {
            if self.buffer.len() + part.len() > MAX_RECORD {
                return Err("child_record_too_large");
            }
            self.buffer.extend_from_slice(part);
            if !part.ends_with(b"\n") {
                continue;
            }
            // Hub prints serde_json pretty objects. Only their closing brace
            // starts in column zero. Agent and review emit compact JSONL.
            if self.buffer.starts_with(b"{\n") && !self.buffer.ends_with(b"\n}\n") {
                continue;
            }
            self.emit(tx)?;
        }
        Ok(())
    }

    fn emit(&mut self, tx: &Sender) -> Result<()> {
        let row: Value = serde_json::from_slice(&self.buffer).map_err(|_| "invalid_child_json")?;
        if !row.is_object() {
            return Err("invalid_child_record");
        }
        self.buffer.clear();
        tx.send(Event::Row(row)).map_err(|_| "job_closed")?;
        self.sent = true;
        Ok(())
    }
}
