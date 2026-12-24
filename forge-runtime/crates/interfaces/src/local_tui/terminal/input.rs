//! Input is byte-oriented. Reads can split a UTF-8 character, escape
//! sequence, or paste at any boundary, even in the terminator.
use std::{
    collections::VecDeque,
    time::{Duration, Instant},
};

use super::Key;

const ESCAPE_DELAY: Duration = Duration::from_millis(40);
const PASTE_LIMIT: usize = 256 * 1024;
const PASTE_END: &[u8] = b"\x1b[201~";

#[derive(Default)]
pub(super) struct Input {
    mode: Mode,
    keys: VecDeque<Key>,
    last_paste: Option<Instant>,
}

#[derive(Default)]
enum Mode {
    #[default]
    Normal,
    Escape(Instant),
    ExpiredEscape,
    Csi(Vec<u8>),
    Ss3,
    Utf8(Vec<u8>),
    Paste(Paste),
    TerminalString(bool),
}

impl Input {
    pub(super) fn pop(&mut self) -> Option<Key> {
        self.keys.pop_front()
    }

    pub(super) fn wait(&self, timeout: Duration) -> Duration {
        match self.mode {
            Mode::Escape(start) => timeout.min(ESCAPE_DELAY.saturating_sub(start.elapsed())),
            _ => timeout,
        }
    }

    pub(super) fn expire(&mut self) -> Option<Key> {
        if let Mode::Escape(start) = self.mode
            && start.elapsed() >= ESCAPE_DELAY
        {
            // Keep recognizing a delayed bracketed-paste opener even after
            // reporting the standalone Escape to the keyboard controller.
            self.mode = Mode::ExpiredEscape;
            return Some(Key::Esc);
        }
        None
    }

    // The terminal only feeds one bounded read after draining the key queue.
    pub(super) fn feed(&mut self, bytes: &[u8]) {
        // A delayed paste must never become a sequence of hotkeys on a
        // timeout. Only a separate, deliberate interrupt can abandon it.
        if bytes == [3]
            && self
                .last_paste
                .is_some_and(|t| t.elapsed() >= Duration::from_millis(500))
        {
            self.mode = Mode::Normal;
            self.keys.push_back(Key::Esc);
        } else {
            for &byte in bytes {
                self.consume(byte);
            }
        }
        self.last_paste = matches!(self.mode, Mode::Paste(_)).then(Instant::now);
    }

    fn consume(&mut self, byte: u8) {
        // Raw mode disables ISIG. A truncated control sequence must never
        // strand the user without their interrupt key. A paste stays inert.
        if byte == 3 && !matches!(self.mode, Mode::Paste(_)) {
            self.mode = Mode::Normal;
            self.keys.push_back(Key::Ctrl('c'));
            return;
        }
        match std::mem::take(&mut self.mode) {
            Mode::ExpiredEscape if byte == b'[' => self.mode = Mode::Csi(Vec::new()),
            Mode::Normal | Mode::ExpiredEscape => self.normal(byte),
            Mode::Escape(_) => self.escape(byte),
            Mode::Csi(sequence) => self.csi(sequence, byte),
            Mode::Ss3 if byte == 27 => self.mode = Mode::Escape(Instant::now()),
            Mode::Ss3 => self.navigation(&[byte]),
            Mode::Utf8(prefix) => self.utf8(prefix, byte),
            Mode::Paste(mut paste) => {
                if paste.append(byte) {
                    if let Some(key) = paste.finish() {
                        self.keys.push_back(key);
                    }
                } else {
                    self.mode = Mode::Paste(paste);
                }
            }
            Mode::TerminalString(escaped) => {
                if byte != 7 && !(escaped && byte == b'\\') {
                    self.mode = Mode::TerminalString(byte == 27);
                }
            }
        }
    }

    fn normal(&mut self, byte: u8) {
        let key = match byte {
            b'\r' => Key::Enter,
            b'\t' => Key::Tab,
            8 | 127 => Key::Backspace,
            1..=26 => Key::Ctrl(char::from(b'a' + byte - 1)),
            27 => {
                self.mode = Mode::Escape(Instant::now());
                return;
            }
            32..=126 => Key::Char(char::from(byte)),
            0xc2..=0xf4 => {
                self.mode = Mode::Utf8(vec![byte]);
                return;
            }
            _ => return,
        };
        self.keys.push_back(key);
    }

    fn utf8(&mut self, mut prefix: Vec<u8>, byte: u8) {
        if !(0x80..=0xbf).contains(&byte) {
            self.normal(byte);
            return;
        }
        prefix.push(byte);
        match str::from_utf8(&prefix) {
            Ok(text) => {
                if let Some(ch) = text.chars().next().filter(|c| !c.is_control()) {
                    self.keys.push_back(Key::Char(ch));
                }
            }
            Err(e) if e.error_len().is_none() => self.mode = Mode::Utf8(prefix),
            Err(_) => {}
        }
    }

    fn escape(&mut self, byte: u8) {
        match byte {
            b'[' => self.mode = Mode::Csi(Vec::new()),
            b'O' => self.mode = Mode::Ss3,
            b']' | b'P' | b'X' | b'^' | b'_' => self.mode = Mode::TerminalString(false),
            _ => {
                self.keys.push_back(Key::Esc);
                self.normal(byte);
            }
        }
    }

    fn csi(&mut self, mut sequence: Vec<u8>, byte: u8) {
        if byte == 27 {
            self.mode = Mode::Escape(Instant::now());
        } else if (0x40..=0x7e).contains(&byte) {
            sequence.push(byte);
            if sequence == b"200~" {
                self.mode = Mode::Paste(Paste::default());
            } else {
                self.navigation(&sequence);
            }
        } else {
            // Drain oversized sequences until the final byte. Never dispatch
            // unsupported function keys or modifiers as command characters.
            if sequence.len() < 16 {
                sequence.push(byte);
            }
            self.mode = Mode::Csi(sequence);
        }
    }

    fn navigation(&mut self, sequence: &[u8]) {
        let key = match sequence {
            b"A" => Key::Up,
            b"B" => Key::Down,
            b"C" => Key::Right,
            b"D" => Key::Left,
            b"H" | b"1~" | b"7~" => Key::Home,
            b"F" | b"4~" | b"8~" => Key::End,
            b"3~" => Key::Delete,
            b"5~" => Key::PageUp,
            b"6~" => Key::PageDown,
            b"Z" => Key::BackTab,
            _ => return,
        };
        self.keys.push_back(key);
    }
}

#[derive(Default)]
struct Paste {
    data: Vec<u8>,
    matched: usize,
    overflow: bool,
}

impl Paste {
    fn append(&mut self, byte: u8) -> bool {
        if self.data.len() < PASTE_LIMIT + PASTE_END.len() {
            self.data.push(byte);
        } else {
            self.overflow = true;
        }
        if byte == PASTE_END[self.matched] {
            self.matched += 1;
        } else {
            self.matched = usize::from(byte == PASTE_END[0]);
        }
        self.matched == PASTE_END.len()
    }

    fn finish(mut self) -> Option<Key> {
        if self.overflow {
            return None;
        }
        self.data.truncate(self.data.len() - PASTE_END.len());
        let mut text = String::from_utf8(self.data).ok()?;
        text.retain(|c| matches!(c, '\r' | '\n' | '\t') || !c.is_control());
        let text = text.replace("\r\n", "\n").replace('\r', "\n");
        Some(Key::Paste(text))
    }
}

#[test]
fn an_interrupted_paste_never_times_out_into_commands() {
    let mut decoder = Input::default();
    decoder.feed(b"\x1b[200~ay");
    decoder.last_paste = Some(Instant::now().checked_sub(Duration::from_secs(2)).unwrap());
    decoder.feed(b"dy");
    assert_eq!(decoder.pop(), None);
    decoder.last_paste = Some(Instant::now().checked_sub(Duration::from_secs(2)).unwrap());
    decoder.feed(b"\x03");
    assert_eq!(decoder.pop(), Some(Key::Esc));
    decoder.feed(b"q");
    assert_eq!(decoder.pop(), Some(Key::Char('q')));
    decoder.feed(b"\r\n");
    assert_eq!(decoder.pop(), Some(Key::Enter));
    assert_eq!(decoder.pop(), Some(Key::Ctrl('j')));
}

#[test]
fn delayed_escape_prefix_cannot_turn_pasted_text_into_shortcuts() {
    let mut input = Input {
        mode: Mode::Escape(Instant::now().checked_sub(Duration::from_secs(1)).unwrap()),
        ..Input::default()
    };
    assert_eq!(input.expire(), Some(Key::Esc));
    input.feed(b"[200~nNew title\ray\x1b[201~");
    assert_eq!(input.pop(), Some(Key::Paste("nNew title\nay".into())));
    assert_eq!(input.pop(), None);
}

#[test]
fn bracketed_paste_recovers_from_truncated_navigation_sequences() {
    for prefix in [b"\x1bO".as_slice(), b"\x1b[1;", b"\xc2", b"\x1b"] {
        let mut input = Input::default();
        input.feed(prefix);
        input.feed(b"\x1b[200~nNew title\ray\x1b[201~");
        let mut pasted = false;
        while let Some(key) = input.pop() {
            match key {
                Key::Esc => {}
                Key::Paste(value) => {
                    assert_eq!(value, "nNew title\nay");
                    pasted = true;
                }
                _ => panic!("paste decoded as hotkey {key:?}"),
            }
        }
        assert!(pasted);
    }
}
