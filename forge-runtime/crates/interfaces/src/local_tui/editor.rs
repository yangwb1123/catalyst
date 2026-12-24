use super::{
    terminal::Key,
    text::{clip, safe, width},
};
use crate::args::MAX_PROMPT_BYTES;

#[derive(Clone, Copy, PartialEq, Eq)]
pub(super) enum Compose {
    Title,
    Ask,
    Edit,
}

pub(super) struct Editor {
    pub kind: Compose,
    pub value: String,
    cursor: usize,
}

impl Editor {
    pub fn new(kind: Compose) -> Self {
        Self {
            kind,
            value: String::new(),
            cursor: 0,
        }
    }

    pub fn key(&mut self, key: Key) -> Result<(), &'static str> {
        match key {
            Key::Char(c) if !c.is_control() => self.insert(&c.to_string())?,
            Key::Paste(s) => self.insert(&s)?,
            Key::Ctrl('j') if self.kind != Compose::Title => self.insert("\n")?,
            Key::Ctrl('u') => {
                self.value.drain(..self.cursor);
                self.cursor = 0;
            }
            Key::Home | Key::Ctrl('a') => self.cursor = 0,
            Key::End | Key::Ctrl('e') => self.cursor = self.value.len(),
            Key::Left => self.cursor = self.prev(),
            Key::Right => self.cursor = self.value.ceil_char_boundary(self.cursor + 1),
            Key::Backspace if self.cursor > 0 => {
                let left = self.prev();
                self.value.drain(left..self.cursor);
                self.cursor = left;
            }
            Key::Delete if self.cursor < self.value.len() => {
                self.value.remove(self.cursor);
            }
            _ => {}
        }
        Ok(())
    }

    fn prev(&self) -> usize {
        self.value
            .floor_char_boundary(self.cursor.saturating_sub(1))
    }

    fn insert(&mut self, text: &str) -> Result<(), &'static str> {
        if self.kind == Compose::Title && text.chars().any(char::is_control) {
            return Err("A session title must be one line");
        }
        let max = if self.kind == Compose::Title {
            128
        } else {
            MAX_PROMPT_BYTES
        };
        if self.value.len() + text.len() > max {
            return Err("Input too long · paste rejected");
        }
        self.value.insert_str(self.cursor, text);
        self.cursor += text.len();
        Ok(())
    }

    pub fn render(&self, cols: usize) -> String {
        let left = &self.value[..self.cursor];
        let right = &self.value[self.cursor..];
        let budget = cols.saturating_sub(2);
        let begin = left.ceil_char_boundary(left.len().saturating_sub(cols * 4));
        let mut left = safe(&left[begin..]);
        let right = safe(&right[..right.floor_char_boundary(right.len().min(cols * 4))]);
        if width(&left) > budget || begin > 0 {
            let mut remaining = budget.saturating_sub(1);
            let mut start = left.len();
            for (index, c) in left.char_indices().rev() {
                let Some(rest) =
                    remaining.checked_sub(unicode_width::UnicodeWidthChar::width(c).unwrap_or(0))
                else {
                    break;
                };
                start = index;
                remaining = rest;
            }
            left = format!("…{}", &left[start..]);
        }
        format!(
            "{left}\x1b[46;30m \x1b[0m{}",
            clip(&right, budget.saturating_sub(width(&left)))
        )
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn editing_preserves_utf8_boundaries_and_never_executes_a_paste() {
        let mut editor = Editor::new(Compose::Ask);
        for key in [
            Key::Paste("修复\nx".into()),
            Key::Home,
            Key::Right,
            Key::Delete,
            Key::Char('改'),
            Key::End,
            Key::Right,
            Key::Backspace,
        ] {
            editor.key(key).unwrap();
        }
        assert_eq!(editor.value, "修改\n");
        assert!(editor.render(24).contains("修改\\n"));
    }
}
