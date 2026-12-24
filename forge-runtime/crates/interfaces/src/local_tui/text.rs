//! Width is measured before adding any terminal styling. All model, project
//! and Hub strings cross the same terminal-control boundary as the CLI.
use unicode_width::UnicodeWidthChar;

pub(super) fn safe(value: &str) -> String {
    crate::group_context_output::terminal_text(value)
}

fn cells(c: char) -> usize {
    c.width().unwrap_or(0)
}

pub(super) fn width(value: &str) -> usize {
    value.chars().map(cells).sum()
}

pub(super) fn clip(value: &str, cols: usize) -> String {
    if cols == 0 {
        return String::new();
    }
    if width(value) <= cols {
        return value.to_owned();
    }
    let mut remaining = cols - 1;
    let mut out = String::new();
    for ch in value.chars() {
        let Some(left) = remaining.checked_sub(cells(ch)) else {
            break;
        };
        remaining = left;
        out.push(ch);
    }
    out.push('…');
    out
}

pub(super) fn pad(value: &str, cols: usize) -> String {
    let mut out = clip(value, cols);
    out.push_str(&" ".repeat(cols.saturating_sub(width(&out))));
    out
}

pub(super) fn wrap(value: &str, cols: usize) -> Vec<String> {
    let mut lines = Vec::new();
    let mut start = 0;
    let mut used = 0;
    for (index, ch) in value.char_indices() {
        let len = cells(ch);
        if used != 0 && used + len > cols {
            lines.push(value[start..index].to_owned());
            start = index;
            used = 0;
        }
        used += len;
    }
    lines.push(value[start..].to_owned());
    lines
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn measure_wide_and_combining_characters_before_styling() {
        assert_eq!(width("A界e\u{301}"), 4);
        assert_eq!(clip("测试ABC", 4), "测…");
        assert_eq!(pad("修复", 6), "修复  ");
        assert_eq!(wrap("修复x", 3), ["修", "复x"]);
        assert_eq!(width(&pad("abcdef", 0)), 0);
        assert_eq!(safe("\x1b[2J\r\u{202e}"), "\\x1b[2J\\r\\u{202e}");
    }
}
