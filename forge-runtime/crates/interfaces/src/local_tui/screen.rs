//! Fixed-height frame with a project sidebar and a full-width review mode.
use super::{
    Action, App, Compose, Page, diff, field,
    text::{clip, pad, safe, width, wrap},
};

const RESET: &str = "\x1b[0m";
const DIM: &str = "\x1b[2m";
const CYAN: &str = "\x1b[1;36m";
const FOCUS: &str = "\x1b[30;46m";
const GOLD: &str = "\x1b[1;33m";

impl App<'_> {
    pub(super) fn frame(&mut self, (w, h): (usize, usize), small: bool) -> String {
        if small {
            return clip("ForgeOS · resize to 64 × 16 or larger · q quit", w);
        }
        let mut lines = self.header(w);
        let footer = self.footer(w);
        let height = h.saturating_sub(lines.len() + footer.len());
        if self.help {
            let mut help = shortcuts(w);
            help.truncate(height);
            help.resize(height, String::new());
            lines.extend(help);
        } else if self.reviews.patch.is_some() {
            self.diff_body(&mut lines, w, height);
        } else if self.commands.preview.is_some() {
            self.command_body(&mut lines, w, height);
        } else {
            self.body(&mut lines, w, height);
        }
        lines.extend(footer);
        lines.join("\r\n")
    }

    fn mode(&self) -> &'static str {
        if self.following.is_some() {
            return "METADATA ONLY";
        }
        if self.page == Page::Tasks {
            return "LOCAL TASKS";
        }
        if self.page == Page::Commands && self.options.dev {
            return "DECISIONS ENABLED";
        }
        match (self.options.dev, self.options.accept) {
            (true, true) => "REVIEW + ACCEPT",
            (true, false) => "REVIEW ENABLED",
            _ => "READ ONLY",
        }
    }

    fn header(&self, w: usize) -> Vec<String> {
        let mode = self.mode();
        let name = self
            .args
            .project
            .as_deref()
            .and_then(std::path::Path::file_name)
            .map_or_else(|| ".".into(), |v| safe(&v.to_string_lossy()));
        let context = if self.page == Page::Tasks {
            "Project sessions"
        } else if self.page == Page::Approvals {
            "Patch approvals"
        } else if self.page == Page::Commands {
            "Command approvals"
        } else {
            self.options
                .model
                .as_deref()
                .unwrap_or(crate::run_provider::DEFAULT_MODEL)
        };
        let sub = pad(
            &format!("  {name}   /   {}", safe(context)),
            w - 14 - width(mode),
        );
        vec![
            format!(" {CYAN}◆ ForgeOS{RESET}{sub}{CYAN}{mode}{RESET}"),
            self.tabs(w),
            rule(w),
        ]
    }

    fn tabs(&self, w: usize) -> String {
        let mut tabs = String::new();
        let gap = if w < 78 { "" } else { " " };
        for (page, label) in [
            (Page::Sessions, "1 Sessions"),
            (Page::Runs, "2 Runs"),
            (Page::Reviews, "3 Reviews"),
            (Page::Tasks, "4 Tasks"),
            (Page::Approvals, "5 Approvals"),
            (Page::Commands, "6 Commands"),
        ] {
            tabs.push(' ');
            tabs.push_str(if page == self.page { FOCUS } else { DIM });
            tabs.push_str(gap);
            tabs.push_str(label);
            tabs.push_str(gap);
            tabs.push_str(RESET);
        }
        let action = match (self.following.is_some(), w >= 66) {
            (true, true) => "f Back",
            (true, false) => "f",
            (false, true) => "? Help",
            (false, false) => "?",
        };
        format!("{tabs} {DIM}{action}{RESET}")
    }

    fn body(&mut self, lines: &mut Vec<String>, w: usize, h: usize) {
        let side = (w / 4).clamp(20, 34);
        let cols = w - side - 3;
        let (len, selected) = self.list_selection();
        let first = selected.saturating_sub(h / 2).min(len.saturating_sub(h));
        let (title, content) = self.content(cols);
        let start = self.viewport(content.len(), h - 1);
        for i in 0..h {
            let index = first + i;
            let left = self.label(index, side).map_or_else(
                || " ".repeat(side),
                |s| {
                    let item = pad(&format!("  {s}"), side);
                    if index == selected {
                        format!("{FOCUS}{item}{RESET}")
                    } else {
                        item
                    }
                },
            );
            let right = if i == 0 {
                format!("{CYAN}{}{RESET}", clip(&title, cols))
            } else {
                content.get(start + i - 1).cloned().unwrap_or_default()
            };
            lines.push(format!("{left} {DIM}│{RESET} {right}"));
        }
    }

    fn list_selection(&self) -> (usize, usize) {
        match self.page {
            Page::Sessions => (self.history.sessions.len(), self.history.session),
            Page::Runs => (self.history.runs.len(), self.history.run),
            Page::Tasks => (self.board.entries.len(), self.board.index),
            Page::Commands => (self.commands.len(), self.commands.index),
            Page::Reviews | Page::Approvals => (self.reviews.entries.len(), self.reviews.index),
        }
    }

    fn label(&self, i: usize, side: usize) -> Option<String> {
        match self.page {
            Page::Tasks => self.board.label(i, side),
            Page::Commands => self.commands.label(i),
            Page::Sessions => Some(safe(&self.history.sessions.get(i)?.title)),
            Page::Runs => {
                let id = safe(&self.history.runs.get(i)?.run_id);
                let tail = id.get(id.len().saturating_sub(side - 10)..).unwrap_or(&id);
                Some(format!("{:02} · …{tail}", i + 1))
            }
            Page::Approvals if !self.reviews.loaded => None,
            Page::Approvals | Page::Reviews => {
                let item = self.reviews.entries.get(i)?;
                let status = match field(item, "status") {
                    "awaiting_approval" => "waiting".into(),
                    other => safe(other),
                };
                let length = side.saturating_sub(width(&status) + 3).clamp(6, 11);
                let id = field(item, "checkpoint_id")
                    .chars()
                    .take(length)
                    .collect::<String>();
                Some(format!("{} {status}", safe(&id)))
            }
        }
    }

    fn content(&self, w: usize) -> (String, Vec<String>) {
        match self.page {
            Page::Commands => return self.commands.details(w),
            Page::Approvals => return self.approval_details(w),
            Page::Tasks if self.following.is_none() && self.journal.trace.is_empty() => {
                return self.board.details(w);
            }
            _ => {}
        }
        if self.page == Page::Reviews && !self.reviews.showing_run {
            let Some(row) = self.reviews.selected() else {
                return (
                    "No checkpoints".into(),
                    vec!["Start an edit with e in tui --dev.".into()],
                );
            };
            let mut rows = Vec::new();
            for key in ["checkpoint_id", "status", "run_id", "workspace"] {
                if let Some(value) = row[key].as_str() {
                    rows.extend(wrap(&format!("{key}   {}", safe(value)), w));
                }
            }
            rows.push(String::new());
            rows.extend(wrap("Enter  Inspect files and patch    v  Linked run", w));
            return ("Local checkpoint".into(), rows);
        }
        if self.journal.trace.is_empty() && self.following.is_none() {
            if self.page == Page::Runs && self.history.runs.is_empty() {
                return (
                    "No runs in this session".into(),
                    vec!["i   Ask about this project".into()],
                );
            }
            let title = if self.journal.title.is_empty() {
                "Project workspace".into()
            } else {
                safe(&self.journal.title)
            };
            let tips = [
                "",
                "i   Ask about this project",
                "n   Create a session",
                "e   Edit a private copy (--dev)",
                "",
                "Tab   Switch views    ?   Help",
            ];
            return (title, tips.iter().map(|s| clip(s, w)).collect());
        }
        (safe(&self.journal.title), self.journal.trace.render(w))
    }

    fn approval_details(&self, w: usize) -> (String, Vec<String>) {
        if !self.reviews.loaded {
            return ("Refresh approvals".into(), vec!["g  Load inbox".into()]);
        }
        let title = if self.reviews.truncated {
            "Approval inbox · partial list"
        } else {
            "Approval inbox"
        };
        let Some(row) = self.reviews.selected() else {
            let empty = if self.reviews.truncated {
                "No match in the scanned checkpoints"
            } else {
                "No approvals waiting"
            };
            let mut rows = vec![empty.into(), String::new()];
            rows.extend(wrap("3 Reviews · Enter to inspect a pending patch, then p to request approval in tui --dev.", w));
            return (title.into(), rows);
        };
        let mut rows = vec![
            safe(field(row, "checkpoint_id")),
            safe(field(row, "status")),
        ];
        if row["status"] == "awaiting_approval" {
            rows.extend(wrap("Enter  Review the sealed patch", w));
            rows.push(String::new());
            rows.push("Patch SHA-256".into());
            rows.extend(wrap(&safe(field(row, "patch_sha256")), w));
            if let Some(run) = row["run_id"].as_str() {
                rows.extend(wrap(&format!("Run  {}", safe(run)), w));
            }
        } else {
            rows.extend(wrap("Approval status unknown · g Refresh", w));
        }
        (title.into(), rows)
    }

    fn command_body(&mut self, lines: &mut Vec<String>, w: usize, h: usize) {
        let Some(view) = &mut self.commands.preview else {
            return;
        };
        let content = view.lines(w);
        let len = content.len();
        self.scroll_max = len.saturating_sub(h - 1);
        let start = self.scroll.min(self.scroll_max);
        let end = (start + h - 1).min(len);
        let label = format!(" Command · JSON strings · {}–{end}/{len}", start + 1);
        lines.push(format!("{CYAN}{}{RESET}", clip(&label, w)));
        for i in start..start + h - 1 {
            lines.push(content.get(i).cloned().unwrap_or_default());
        }
    }

    fn diff_body(&mut self, lines: &mut Vec<String>, w: usize, h: usize) {
        let Some(view) = self.reviews.patch.as_mut() else {
            return;
        };
        if view.width != w {
            view.lines = diff::lines(&view.data, w);
            view.width = w;
        }
        let count = view.data["files"].as_array().map_or(0, Vec::len);
        let status = safe(field(&view.data, "status"));
        let gate = safe(field(&view.data, "acceptance"));
        let len = view.lines.len();
        let start = self.scroll.min(len.saturating_sub(h - 2));
        self.scroll_max = len.saturating_sub(h - 2);
        let unit = if count == 1 { "file" } else { "files" };
        let info = format!(
            " {count} {unit} · {status} · acceptance {gate} · {}–{}/{len}",
            usize::from(len > 0) + start,
            (start + h - 2).min(len)
        );
        lines.push(format!("{CYAN}{}{RESET}", clip(&info, w)));
        let digest = field(&view.data, "patch_sha256");
        let id = field(&view.data, "checkpoint_id");
        let label = if view.partial {
            "Partial · decisions disabled · use changes show --patch".to_owned()
        } else {
            format!(" {}  ·  sha256 {}", safe(id), safe(digest))
        };
        lines.push(format!("{GOLD}{}{RESET}", clip(&label, w)));
        for i in 0..h - 2 {
            lines.push(view.lines.get(start + i).cloned().unwrap_or_default());
        }
    }

    fn viewport(&mut self, len: usize, rows: usize) -> usize {
        self.scroll_max = len.saturating_sub(rows);
        self.scroll.min(self.scroll_max)
    }

    fn footer(&self, w: usize) -> Vec<String> {
        let mut rows = vec![rule(w)];
        if let Some(action) = self.confirm {
            self.confirmation(action, w, &mut rows);
            return rows;
        }
        if let Some(editor) = &self.editor {
            let label = match editor.kind {
                Compose::Title => "New session",
                Compose::Ask => "Ask · read-only",
                Compose::Edit => "Edit · private copy",
            };
            rows.push(format!(
                " {CYAN}{label}{RESET}    {DIM}Enter submit   Esc cancel{RESET}"
            ));
            rows.push(format!(" {CYAN}❯{RESET} {}", editor.render(w - 3)));
        } else {
            let hints = if self.help {
                "Any key  Back"
            } else {
                self.hints()
            };
            rows.push(format!(" {CYAN}{}{RESET}", clip(hints, w - 1)));
        }
        let mut message = safe(&self.status);
        if let Some(job) = &self.active {
            message = format!("{}   {message}", job.label());
        }
        let color = if message.starts_with('!') { GOLD } else { DIM };
        rows.push(format!(" {color}{}{RESET}", clip(&message, w - 1)));
        rows
    }

    fn confirmation(&self, action: Action, w: usize, rows: &mut Vec<String>) {
        rows.push(format!(
            " {GOLD}{}{RESET}   y  Confirm   any other key  Cancel",
            action.title()
        ));
        if action == Action::CancelTask {
            if let Some(task) = self.board.selected() {
                rows.push(clip(&format!(" Session   {}", safe(&task.title)), w));
                rows.extend(wrap(
                    &format!(" Run       {}", safe(&task.summary.run_id)),
                    w,
                ));
            }
        } else if let Some(view) = &self.commands.preview {
            rows.extend(view.confirmation());
        } else if let Some(patch) = &self.reviews.patch {
            rows.push(clip(
                &format!(
                    " {} · gate {}",
                    safe(field(&patch.data, "checkpoint_id")),
                    safe(field(&patch.data, "acceptance"))
                ),
                w,
            ));
            rows.extend(wrap(&safe(field(&patch.data, "patch_sha256")), w));
        } else {
            rows.extend(
                wrap(&safe(self.journal.resume.as_deref().unwrap_or_default()), w)
                    .into_iter()
                    .take(3),
            );
            let model = self
                .options
                .model
                .as_deref()
                .unwrap_or(crate::run_provider::DEFAULT_MODEL);
            let label = if self.journal.local {
                " Local read only".into()
            } else {
                format!(
                    " Recorded tools · provider model {} · no automatic gate",
                    safe(model)
                )
            };
            rows.push(clip(&label, w));
        }
    }

    fn hints(&self) -> &'static str {
        if self.following.is_some() {
            return "f/Esc Back    PgUp/PgDn Scroll    End Latest    q Quit";
        }
        if self.active.is_some() {
            return "PgUp/PgDn  Scroll";
        }
        if let Some(patch) = &self.reviews.patch {
            if patch.partial {
                return "Esc  Back    g  Refresh    PgUp/PgDn  Scroll";
            }
            if !self.options.dev {
                return "Esc Back    View only · use tui --dev for decisions";
            }
            return match field(&patch.data, "status") {
                "pending" => "p Request approval   a Apply   d Discard   g Refresh   Esc Back",
                "awaiting_approval" => "a Approve and apply   x Reject   g Refresh   Esc Back",
                "applied" => "u Undo    g Refresh    Esc Back    ↑↓ Scroll",
                _ => "Esc Back    ↑↓ Scroll    q Quit",
            };
        }
        match self.page {
            Page::Sessions if !self.options.dev => {
                "i Ask    n New    Tab Switch    ? Help    q Quit"
            }
            Page::Sessions => "i Ask    n New    e Edit    Tab Switch    ? Help    q Quit",
            Page::Runs => "↑↓ Select   f Follow   r Resume   g Refresh   ? Help   q Quit",
            Page::Reviews => "Enter Diff    v Run    r Resume    g Refresh    q Quit",
            Page::Approvals => "↑↓ Select   Enter Diff   g Refresh   3 Reviews   q Quit",
            Page::Commands => self.commands.hints(self.options.dev),
            Page::Tasks if !self.journal.trace.is_empty() => {
                "Esc Back    PgUp/PgDn Scroll    q Quit"
            }
            Page::Tasks => self.board.hints(),
        }
    }
}

fn rule(w: usize) -> String {
    format!("{DIM}{}{RESET}", "─".repeat(w))
}

fn shortcuts(w: usize) -> Vec<String> {
    [
        "Keyboard shortcuts",
        "1/2/3/4/5   Sessions / Runs / Reviews / Tasks / Approvals",
        "Reviews   p Request approval   5 Open the approval inbox",
        "Waiting patch   a Approve and apply   x Reject   y Confirm",
        "6 Commands   Enter Inspect   a Approve   x Reject   y Confirm",
        "Tasks   h/l Pages    f Follow    Enter Answer    c Cancel",
        "↑↓ j/k  Select or scroll    PgUp/PgDn   Scroll transcript",
        "Home/End   First or last line     g   Refresh    q   Quit",
        "n   New session     i   Ask using the selected session",
        "e   New private edit (--dev)     Ctrl+J   Insert newline",
        "Enter   Open diff     v   Inspect linked review run",
        "a / u / d   Apply / Undo / Discard     y   Confirm",
        "r   Resume an incomplete run     Ctrl+C   Stop active run",
        "f   Follow local Run metadata     f / Esc   Leave follow",
        "Agent prompts, history and tools can reach the provider.",
        "Dev commands run as you. Local journals are plaintext.",
    ]
    .iter()
    .map(|s| clip(s, w))
    .collect()
}
