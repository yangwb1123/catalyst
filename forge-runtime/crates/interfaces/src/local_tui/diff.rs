//! Render a checkpoint's Git patch without interpreting terminal controls from
//! paths, hunk headers or code. Only the original CLI can return exact bytes.
use std::collections::VecDeque;

use serde_json::Value;

use super::text;
use crate::changes::visible_patch_text as visible;

#[cfg(test)]
mod tests;

const RESET: &str = "\x1b[0m";
const CYAN: &str = "\x1b[1;36m";
const DIM: &str = "\x1b[2m";
const RED: &str = "\x1b[31m";
const GREEN: &str = "\x1b[32m";
const AMBER: &str = "\x1b[33m";
const SPLIT_AT: usize = 76;
const MAX_BYTES: usize = 128 * 1024;
const MAX_ROWS: usize = 2_000;
const MAX_LINE: usize = 4_096;

struct Preview<'a> {
    body: &'a str,
    warning: Option<&'static str>,
}

fn binary(row: &str) -> bool {
    row == "GIT binary patch" || row.starts_with("Binary files ")
}

// Stop on a complete record. A single 8 MiB line or millions of tiny input
// rows must not expand into an unbounded vector of terminal strings.
fn preview(show: &Value) -> Preview<'_> {
    let Some(patch) = show["patch"].as_str() else {
        let warning = if show["patch_base64"].is_string() {
            "Non-UTF-8 patch. Inspect patch_base64 with the CLI."
        } else {
            "Patch unavailable. Refresh or inspect it with the CLI."
        };
        return Preview {
            body: "",
            warning: Some(warning),
        };
    };
    let mut warning = None;
    let mut end = 0;
    for (i, row) in patch.split_inclusive('\n').enumerate() {
        if i >= MAX_ROWS || row.len() > MAX_LINE || end + row.len() > MAX_BYTES {
            warning = Some("Preview truncated. Inspect the complete patch with the CLI.");
            break;
        }
        if binary(row.trim_end_matches('\n')) {
            warning = Some("Binary patch. Inspect the complete patch with the CLI.");
        }
        end += row.len();
    }
    Preview {
        body: &patch[..end],
        warning,
    }
}

pub(super) fn is_partial(show: &Value) -> bool {
    preview(show).warning.is_some()
}

pub(super) fn lines(show: &Value, width: usize) -> Vec<String> {
    if width == 0 {
        return Vec::new();
    }
    if width < 8 {
        return vec![text::clip("Expand terminal", width)];
    }
    let mut view = View {
        cols: width.min(500),
        rows: Vec::new(),
    };
    let patch = preview(show);
    if let Some(reason) = patch.warning {
        view.label(AMBER, &format!("Partial preview · {reason}"));
    }
    if patch.body.is_empty() {
        if patch.warning.is_none() {
            view.label(DIM, "No changes.");
        } else if let Some(files) = show["files"].as_array() {
            for file in files.iter().take(24) {
                if let Some(path) = file["path"].as_str() {
                    view.label(DIM, &format!("  {}", text::clip(&text::safe(path), 240)));
                }
            }
        }
        return view.rows;
    }
    if view.split() {
        view.pair("BEFORE", "AFTER", DIM, DIM);
    }
    view.render(patch.body);
    if patch.warning.is_some() {
        view.label(
            AMBER,
            "Partial preview · inspect the full patch before deciding.",
        );
    }
    view.rows
}

struct View {
    cols: usize,
    rows: Vec<String>,
}

impl View {
    fn split(&self) -> bool {
        self.cols >= SPLIT_AT
    }

    fn label(&mut self, style: &str, value: &str) {
        for line in text::wrap(&text::safe(value), self.cols) {
            self.rows.push(format!("{style}{line}{RESET}"));
        }
    }

    fn render(&mut self, patch: &str) {
        // str::lines() would swallow CR in a change from LF to CRLF.
        let mut input = patch.split_terminator('\n').peekable();
        let mut removed = VecDeque::new();
        let mut numbers = None;
        let mut in_binary = false;
        while let Some(row) = input.next() {
            if in_binary && !row.starts_with("diff --git ") {
                continue;
            }
            if let Some(header) = row.strip_prefix("diff --git ") {
                self.flush(&mut removed);
                numbers = None;
                in_binary = false;
                self.label(CYAN, &format!("▸ {}", file_name(header)));
            } else if binary(row) {
                in_binary = true;
                self.label(AMBER, "Binary data omitted");
            } else if row.starts_with("@@ ") {
                self.flush(&mut removed);
                numbers = hunk(row);
                self.label(CYAN, row);
            } else if let Some(ref mut cursor) = numbers
                && let Some(mut line) = cursor.code(row)
            {
                line.no_newline = input.next_if_eq(&r"\ No newline at end of file").is_some();
                self.code(line, &mut removed);
            } else if !row.starts_with("index ")
                && !row.starts_with("--- ")
                && !row.starts_with("+++ ")
            {
                self.flush(&mut removed);
                self.label(DIM, row);
            }
        }
        self.flush(&mut removed);
    }

    fn code<'a>(&mut self, line: Code<'a>, removed: &mut VecDeque<Code<'a>>) {
        if !self.split() {
            let style = line.style();
            for row in line.format(self.cols, Side::Unified) {
                self.rows.push(format!("{style}{row}{RESET}"));
            }
        } else if line.marker == '-' {
            removed.push_back(line);
        } else if line.marker == '+' {
            self.columns(removed.pop_front(), Some(line));
        } else {
            self.flush(removed);
            self.columns(Some(line), Some(line));
        }
    }

    fn flush(&mut self, removed: &mut VecDeque<Code<'_>>) {
        for line in removed.drain(..) {
            self.columns(Some(line), None);
        }
    }

    fn pane_width(&self) -> usize {
        (self.cols - 3) / 2
    }

    fn columns(&mut self, old: Option<Code<'_>>, new: Option<Code<'_>>) {
        let cols = self.pane_width();
        let left = old
            .map(|line| line.format(cols, Side::Old))
            .unwrap_or_default();
        let right = new
            .map(|line| line.format(cols, Side::New))
            .unwrap_or_default();
        for idx in 0..left.len().max(right.len()) {
            self.pair(
                left.get(idx).map_or("", String::as_str),
                right.get(idx).map_or("", String::as_str),
                old.map_or("", Code::style),
                new.map_or("", Code::style),
            );
        }
    }

    fn pair(&mut self, old: &str, new: &str, left: &str, right: &str) {
        let old = text::pad(old, self.pane_width());
        self.rows.push(format!(
            "{left}{old}{RESET} {DIM}│{RESET} {right}{new}{RESET}"
        ));
    }
}

#[derive(Clone, Copy)]
enum Side {
    Old,
    New,
    Unified,
}

struct Numbers {
    old: u64,
    new: u64,
}

fn hunk(row: &str) -> Option<Numbers> {
    let mut fields = row.strip_prefix("@@ ")?.split_ascii_whitespace();
    let old = fields
        .next()?
        .strip_prefix('-')?
        .split(',')
        .next()?
        .parse()
        .ok()?;
    let new = fields
        .next()?
        .strip_prefix('+')?
        .split(',')
        .next()?
        .parse()
        .ok()?;
    Some(Numbers { old, new })
}

impl Numbers {
    fn code<'a>(&mut self, row: &'a str) -> Option<Code<'a>> {
        let (prefix, body) = row.split_at_checked(1)?;
        let marker = prefix.chars().next()?;
        if !matches!(marker, ' ' | '+' | '-') {
            return None;
        }
        let old = (marker != '+').then_some(self.old);
        let new = (marker != '-').then_some(self.new);
        self.old = self.old.saturating_add(u64::from(old.is_some()));
        self.new = self.new.saturating_add(u64::from(new.is_some()));
        Some(Code {
            old,
            new,
            marker,
            body,
            no_newline: false,
        })
    }
}

#[derive(Clone, Copy)]
struct Code<'a> {
    old: Option<u64>,
    new: Option<u64>,
    marker: char,
    body: &'a str,
    no_newline: bool,
}

impl Code<'_> {
    fn style(self) -> &'static str {
        match self.marker {
            '+' => GREEN,
            '-' => RED,
            _ => DIM,
        }
    }

    fn gutter(self, side: Side, cols: usize) -> String {
        let old = self.old.map(|n| n.to_string()).unwrap_or_default();
        let new = self.new.map(|n| n.to_string()).unwrap_or_default();
        let numbers = match side {
            Side::Old => format!("{old:>4} "),
            Side::New => format!("{new:>4} "),
            Side::Unified => format!("{old:>4} {new:>4} "),
        };
        let numbers = if numbers.len() + 8 <= cols {
            &numbers
        } else {
            ""
        };
        format!("{numbers}{} ", self.marker)
    }

    fn format(self, cols: usize, side: Side) -> Vec<String> {
        let prefix = self.gutter(side, cols);
        let indent = " ".repeat(prefix.len());
        let available = cols - prefix.len();
        let mut parts = text::wrap(&visible(self.body), available);
        if parts.is_empty() {
            parts.push(String::new());
        }
        if self.no_newline {
            parts.extend(text::wrap(r"\ No newline at end of file", available));
        }
        for (idx, part) in parts.iter_mut().enumerate() {
            part.insert_str(0, if idx == 0 { &prefix } else { &indent });
        }
        parts
    }
}

// The no-index diff uses the same relative name on both sides, with
// before/after varying on additions and deletions. Verify the two equal
// halves before abbreviating, even for a path containing " b/after/".
fn file_name(header: &str) -> String {
    let quoted = header.strip_prefix('"').and_then(|h| h.strip_suffix('"'));
    let join = if quoted.is_some() { r#"" "b/"# } else { " b/" };
    for prefix in ["a/before/", "a/after/"] {
        let Some(rest) = quoted.unwrap_or(header).strip_prefix(prefix) else {
            continue;
        };
        for folder in ["before/", "after/"] {
            let separator = format!("{join}{folder}");
            let Some(size) = rest.len().checked_sub(separator.len()) else {
                continue;
            };
            if let Some((name, tail)) = rest.split_at_checked(size / 2)
                && tail.strip_prefix(&separator) == Some(name)
            {
                return if quoted.is_some() {
                    unquote(name).unwrap_or_else(|| header.to_owned())
                } else {
                    name.to_owned()
                };
            }
        }
    }
    header.to_owned()
}

// Quoted no-index names use octal escapes for all non-ASCII bytes. Decode
// those for display only, then escape unsafe characters via View::label.
fn unquote(name: &str) -> Option<String> {
    let mut bytes = Vec::new();
    let mut input = name.bytes();
    while let Some(byte) = input.next() {
        if byte != b'\\' {
            bytes.push(byte);
            continue;
        }
        let first = input.next()?;
        if matches!(first, b'0'..=b'3') {
            let digits = [first, input.next()?, input.next()?];
            let octal = std::str::from_utf8(&digits).ok()?;
            bytes.push(u8::from_str_radix(octal, 8).ok()?);
        } else {
            // Keep quoted backslashes and named control escapes explicit.
            bytes.extend([b'\\', first]);
        }
    }
    String::from_utf8(bytes).ok()
}
