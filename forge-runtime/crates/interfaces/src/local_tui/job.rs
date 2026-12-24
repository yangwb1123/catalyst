//! Keep the terminal responsive while a local CLI invocation runs. The
//! worker owns both the child and its pipes. A small queue applies backpressure
//! to streamed deltas and a dropped receiver releases a blocked sender.
use nix::{
    sys::signal::{Signal, kill},
    unistd::Pid,
};
use serde_json::Value;
use std::{
    io,
    os::unix::process::CommandExt,
    process::{Child, Command, Stdio},
    sync::{
        Arc, Mutex, MutexGuard, PoisonError,
        atomic::{AtomicBool, Ordering},
        mpsc::{self, Receiver, SyncSender, TryRecvError},
    },
    thread::{self, JoinHandle},
    time::{Duration, Instant},
};

mod pipes;
#[cfg(test)]
mod tests;

const TICK: Duration = Duration::from_millis(8);

#[derive(Debug)]
pub(super) enum Event {
    Row(Value),
    End {
        code: Option<i32>,
        error: Option<String>,
    },
}

impl Event {
    fn failed(reason: &str) -> Self {
        Self::End {
            code: None,
            error: Some(reason.to_owned()),
        }
    }
}

struct Control {
    child: Mutex<Child>,
    abort: AtomicBool,
}

impl Control {
    fn child(&self) -> MutexGuard<'_, Child> {
        self.child.lock().unwrap_or_else(PoisonError::into_inner)
    }

    // Cancellation bypasses the bounded row queue. Hold the same lock as
    // the reaper so the PID cannot be recycled between try_wait and kill.
    fn interrupt(&self) -> bool {
        let mut child = self.child();
        if !matches!(child.try_wait(), Ok(None)) {
            return false;
        }
        if let Ok(pid) = i32::try_from(child.id()) {
            let _ = kill(Pid::from_raw(pid), Signal::SIGINT);
        }
        true
    }
}

pub(super) struct Job {
    control: Arc<Control>,
    events: Option<Receiver<Event>>,
    worker: Option<JoinHandle<()>>,
}

impl Job {
    pub(super) fn start(mut command: Command, input: Option<String>) -> io::Result<Self> {
        command
            .process_group(0)
            .stdin(if input.is_some() {
                Stdio::piped()
            } else {
                Stdio::null()
            })
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());
        let control = Arc::new(Control {
            child: Mutex::new(command.spawn()?),
            abort: AtomicBool::new(false),
        });
        let child = Owned(Arc::clone(&control));
        let (tx, events) = mpsc::sync_channel(4);
        let worker = thread::Builder::new()
            .name("forge-local-job".into())
            .spawn(move || {
                let event = child.run(input.as_deref(), &tx);
                // Even protocol failures must finish cleanup before End.
                drop(child);
                let _ = tx.send(event.unwrap_or_else(Event::failed));
            })?;
        Ok(Self {
            control,
            events: Some(events),
            worker: Some(worker),
        })
    }

    pub(super) fn poll(&mut self) -> Option<Event> {
        let event = match self.events.as_ref()?.try_recv() {
            Ok(event) => event,
            Err(TryRecvError::Empty) => return None,
            Err(TryRecvError::Disconnected) => Event::failed("worker_disconnected"),
        };
        if matches!(event, Event::End { .. }) {
            self.events = None;
        }
        Some(event)
    }

    pub(super) fn cancel(&mut self) {
        self.control.interrupt();
    }
}

impl Drop for Job {
    fn drop(&mut self) {
        self.control.abort.store(true, Ordering::Release);
        self.events = None;
        if let Some(worker) = self.worker.take() {
            let _ = worker.join();
        }
    }
}

struct Owned(Arc<Control>);

impl Owned {
    fn run(&self, input: Option<&str>, tx: &SyncSender<Event>) -> Result<Event, &'static str> {
        let mut pipes =
            pipes::Pipes::open(&mut self.0.child(), input.unwrap_or_default().as_bytes())?;
        let mut exited = None;
        loop {
            if self.0.abort.load(Ordering::Acquire) {
                return Err("job_closed");
            }
            let status = self.0.child().try_wait().map_err(|_| "child_wait_failed")?;
            let progress = pipes.pump(tx)?;
            if let Some(status) = status {
                // A temporarily idle pipe is not EOF. Another thread can
                // still hold an inherited writer until it completes exec.
                if pipes.drained() {
                    return pipes.finish(status, tx);
                }
                if exited.get_or_insert_with(Instant::now).elapsed() > Duration::from_secs(5) {
                    return Err("child_pipe_still_open");
                }
            }
            if !progress {
                thread::sleep(TICK);
            }
        }
    }
}

impl Drop for Owned {
    fn drop(&mut self) {
        if !self.0.interrupt() {
            return;
        }
        // Bounded fallback for UI teardown or broken streams only. Normal
        // cancellation lets the runtime finish journaling without a deadline.
        let deadline = Instant::now() + Duration::from_secs(2);
        while Instant::now() < deadline {
            thread::sleep(TICK);
            if !matches!(self.0.child().try_wait(), Ok(None)) {
                return;
            }
        }
        let _ = self.0.child().kill();
        let _ = self.0.child().wait();
    }
}
