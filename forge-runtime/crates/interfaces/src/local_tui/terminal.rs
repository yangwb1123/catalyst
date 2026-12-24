//! A short-lived, Unix terminal lease. Any fallible work after entering raw
//! mode runs with the restoration guard in place.
use rustix::{
    event::{PollFd, PollFlags, Timespec, poll},
    io::{Errno, read},
    termios::{OptionalActions, Termios, tcgetattr, tcgetwinsize, tcsetattr},
};
use std::{
    io::{self, IsTerminal, Write},
    time::Duration,
};

mod input;
#[cfg(test)]
mod tests;

use input::Input;

const ENTER: &str = "\x1b[?1049h\x1b[?25l\x1b[?2004h\x1b[?7l\x1b[2J\x1b[H";
const LEAVE: &str = "\x1b[0m\x1b[?7h\x1b[?2004l\x1b[?25h\x1b[?1049l";

#[derive(Debug, Eq, PartialEq)]
pub(super) enum Key {
    Char(char),
    Paste(String),
    Enter,
    Esc,
    Tab,
    BackTab,
    Backspace,
    Delete,
    Up,
    Down,
    Left,
    Right,
    Home,
    End,
    PageUp,
    PageDown,
    Ctrl(char),
}

pub(super) struct Terminal {
    saved: Termios,
    output: io::Stdout,
    input: Input,
}

impl Terminal {
    pub(super) fn open() -> io::Result<Self> {
        let stdin = io::stdin();
        if !stdin.is_terminal() || !io::stdout().is_terminal() {
            return Err(io::Error::other(
                "tui requires a terminal on stdin and stdout",
            ));
        }
        let saved = tcgetattr(&stdin)?;
        let mut raw = saved.clone();
        raw.make_raw();
        tcsetattr(&stdin, OptionalActions::Flush, &raw)?;
        let terminal = Self {
            saved,
            output: io::stdout(),
            input: Input::default(),
        };
        write_screen(&terminal.output, ENTER)?;
        Ok(terminal)
    }

    pub(super) fn size(&self) -> (usize, usize) {
        tcgetwinsize(&self.output)
            .ok()
            .filter(|size| size.ws_col > 0 && size.ws_row > 0)
            .map_or((80, 24), |size| {
                (
                    usize::from(size.ws_col).min(512),
                    usize::from(size.ws_row).min(256),
                )
            })
    }

    pub(super) fn draw(&mut self, frame: &str) -> io::Result<()> {
        // Keep the erase and repaint together. A shorter frame must leave no
        // previous content (including a patch or prompt) visible underneath.
        write_screen(&self.output, &format!("\x1b[0m\x1b[H\x1b[2J{frame}\x1b[0m"))
    }

    pub(super) fn poll(&mut self, timeout_ms: u16) -> io::Result<Option<Key>> {
        if let Some(key) = self.input.pop() {
            return Ok(Some(key));
        }
        let wait = self
            .input
            .wait(Duration::from_millis(u64::from(timeout_ms)));
        let mut bytes = [0; 4096];
        match read_input(wait, &mut bytes) {
            Ok(0) => Ok(self.input.expire()),
            Ok(n) => {
                self.input.feed(&bytes[..n]);
                Ok(self.input.pop())
            }
            Err(e) if e.kind() == io::ErrorKind::Interrupted => Ok(None),
            Err(e) => Err(e),
        }
    }
}

impl Drop for Terminal {
    fn drop(&mut self) {
        // Discard outstanding input so a partial paste cannot reach the shell.
        while tcsetattr(io::stdin(), OptionalActions::Flush, &self.saved) == Err(Errno::INTR) {}
        let _ = write_screen(&self.output, LEAVE);
    }
}

fn write_screen(output: &io::Stdout, text: &str) -> io::Result<()> {
    let mut stdout = output.lock();
    stdout.write_all(text.as_bytes())?;
    stdout.flush()
}

fn read_input(wait: Duration, bytes: &mut [u8]) -> io::Result<usize> {
    let stdin = io::stdin();
    let mut fds = [PollFd::new(&stdin, PollFlags::IN)];
    let timeout = Timespec::try_from(wait).map_err(io::Error::other)?;
    if poll(&mut fds, Some(&timeout))? == 0 {
        return Ok(0);
    }
    if fds[0].revents().contains(PollFlags::IN) {
        // Use a direct read so no unread bytes are held in a Rust buffer
        // while poll waits on the underlying descriptor.
        let n = read(stdin, bytes)?;
        if n > 0 {
            return Ok(n);
        }
    }
    Err(io::Error::new(
        io::ErrorKind::UnexpectedEof,
        "terminal closed",
    ))
}
