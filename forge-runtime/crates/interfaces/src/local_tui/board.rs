//! The cross-session list owns its selection and never opens a full Run
//! journal. Only an explicit answer request can populate a private transcript.
use super::{
    Action, App, Journal, Page, Result,
    terminal::Key,
    text::{clip, pad, safe, wrap},
};
use crate::{
    args::Args,
    local_runtime::{Task, cancel_task, task_answer, task_page},
    runtime_domain::{OwnedRunCursor, OwnedRunStatus},
};

const PAGE_SIZE: usize = 20;
const NO_SELECTION: &str = "Select a task first";
const CANNOT_CANCEL: &str = "Only nonterminal Control tasks can be cancelled";

#[derive(Default)]
pub(super) struct Board {
    pub entries: Vec<Task>,
    pub index: usize,
    pages: Vec<OwnedRunCursor>,
    has_more: bool,
}

impl Board {
    pub fn selected(&self) -> Option<&Task> {
        self.entries.get(self.index)
    }

    fn cancellable(&self) -> Result<&Task> {
        let task = self.selected().ok_or(NO_SELECTION)?;
        if task.control && task.summary.status == OwnedRunStatus::Nonterminal {
            Ok(task)
        } else {
            Err(CANNOT_CANCEL)
        }
    }

    fn next(&mut self) -> Result<()> {
        if !self.has_more {
            return Err("Already at the oldest tasks");
        }
        let last = &self.entries.last().ok_or(NO_SELECTION)?.summary;
        self.pages.push(OwnedRunCursor {
            created_at_ms: last.created_at_ms,
            run_id: last.run_id.clone(),
        });
        Ok(())
    }

    fn refresh(&mut self, args: &Args) -> Result<()> {
        // Only retain page boundaries, not the rows or private text from
        // earlier pages. A revoked cursor must fail closed.
        let old = self.selected().map(|task| task.summary.run_id.clone());
        let pages = std::mem::take(&mut self.pages);
        *self = Self::default();
        let (entries, has_more) = task_page(args, pages.last(), PAGE_SIZE)?;
        self.index = entries
            .iter()
            .position(|entry| Some(&entry.summary.run_id) == old.as_ref())
            .unwrap_or(0);
        self.entries = entries;
        self.has_more = has_more;
        self.pages = pages;
        Ok(())
    }

    pub fn label(&self, i: usize, side: usize) -> Option<String> {
        let task = self.entries.get(i)?;
        let glyph = match task.summary.status {
            OwnedRunStatus::Completed => "✓",
            OwnedRunStatus::Nonterminal => "○",
            OwnedRunStatus::Failed => "!",
            OwnedRunStatus::Cancelled => "×",
            OwnedRunStatus::LimitExceeded => "↑",
        };
        // Runs in the same session share a title. Leave room for a short
        // visual cue even on narrow screens. Actions always use the full ID.
        let id = safe(&task.summary.run_id);
        let start = id.char_indices().rev().nth(5).map_or(0, |(i, _)| i);
        let tail = clip(&id[start..], 6);
        let title = pad(&safe(&task.title), side.saturating_sub(11));
        Some(format!("{glyph} {title} {tail}"))
    }

    pub fn details(&self, cols: usize) -> (String, Vec<String>) {
        let page = self.pages.len() + 1;
        let more = if self.has_more { " · l Older" } else { "" };
        let heading = format!("Task center · Page {page}{more}");
        let Some(task) = self.selected() else {
            return (heading, vec![clip("No tasks here · g Refresh", cols)]);
        };
        let source = if task.control { "Control" } else { "Observe" };
        let status = match task.summary.status {
            OwnedRunStatus::Completed => "completed",
            OwnedRunStatus::Nonterminal => "nonterminal",
            OwnedRunStatus::Failed => "failed",
            OwnedRunStatus::Cancelled => "cancelled",
            OwnedRunStatus::LimitExceeded => "limit_exceeded",
        };
        let seq = task.summary.latest_sequence;
        let mut lines = wrap(&format!("{source} · {status} · seq {seq}"), cols);
        lines.push(clip(&format!("Session   {}", safe(&task.title)), cols));
        lines.extend(wrap(
            &format!("Run       {}", safe(&task.summary.run_id)),
            cols,
        ));
        lines.push(String::new());
        if task.summary.status == OwnedRunStatus::Nonterminal {
            lines.extend(wrap(
                "A nonterminal task may have stopped. Follow to check progress.",
                cols,
            ));
        }
        lines.extend(wrap(
            &format!("Session ID   {}", safe(&task.conversation_id)),
            cols,
        ));
        (heading, lines)
    }

    pub fn hints(&self) -> &'static str {
        match self.selected() {
            None => "g Refresh    Tab Switch    q Quit",
            Some(t) if t.control && t.summary.status == OwnedRunStatus::Completed => {
                "↑↓ Select  h/l Pages  g Refresh  f Follow  Enter Answer  q Quit"
            }
            Some(t) if t.control && t.summary.status == OwnedRunStatus::Nonterminal => {
                "↑↓ Select  h/l Pages  g Refresh  f Follow  c Cancel  q Quit"
            }
            _ => "↑↓ Select  h/l Pages  g Refresh  f Follow  q Quit",
        }
    }
}

impl App<'_> {
    pub(super) fn refresh_tasks(&mut self) -> Result<()> {
        self.journal = Journal::default();
        self.scroll = 0;
        self.board.refresh(self.args)?;
        self.status = "Tasks refreshed".into();
        Ok(())
    }

    pub(super) fn task_key(&mut self, key: &Key) -> Result<()> {
        match key {
            Key::Char('g') => self.board = Board::default(),
            Key::Char('l' | ']') => self.board.next()?,
            Key::Char('h' | '[') => {
                self.board
                    .pages
                    .pop()
                    .ok_or("Already at the newest tasks")?;
            }
            Key::Char('f') => {
                let task = self.board.selected().ok_or(NO_SELECTION)?;
                return self.follow_run(
                    task.conversation_id.clone(),
                    task.summary.run_id.clone(),
                    task.summary.latest_sequence,
                );
            }
            Key::Char('c') => {
                self.board.cancellable()?;
                self.confirm = Some(Action::CancelTask);
                return Ok(());
            }
            Key::Enter => return self.open_task_answer(),
            Key::Esc if !self.journal.trace.is_empty() => {}
            _ => return Ok(()),
        }
        self.refresh_tasks()
    }

    fn open_task_answer(&mut self) -> Result<()> {
        self.journal = Journal::default();
        let task = self.board.selected().ok_or(NO_SELECTION)?;
        if !task.control || task.summary.status != OwnedRunStatus::Completed {
            return Err("Only completed Control tasks have answers here");
        }
        let id = &task.summary.run_id;
        match task_answer(self.args, &task.conversation_id, id) {
            Ok(answer) => {
                self.journal.title = format!("Task answer · {id}");
                self.journal.trace.push("Agent", &answer);
                self.scroll = 0;
                self.status = "Task answer · Esc to return".into();
                Ok(())
            }
            Err(message) => {
                self.board = Board::default();
                Err(message)
            }
        }
    }

    // No background refresh can retarget this selection while the modal is
    // open. The Runtime checks project, session and control binding again.
    pub(super) fn cancel_selected_task(&mut self) -> Result<()> {
        if self.page != Page::Tasks {
            return Err(NO_SELECTION);
        }
        let task = self.board.cancellable()?;
        if let Err(message) = cancel_task(self.args, &task.conversation_id, &task.summary.run_id) {
            self.board = Board::default();
            return Err(message);
        }
        self.status = "Cancellation requested · g Refresh or f Follow to verify".into();
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{
        args::{Command, TuiOptions},
        local_tui::{Reviews, history::History, text::width},
        runtime_domain::OwnedRunSummary,
    };

    fn task(name: &str, status: OwnedRunStatus, control: bool) -> Task {
        Task {
            conversation_id: "session".into(),
            title: "历史\x1b[2J\u{202e}".into(),
            control,
            summary: OwnedRunSummary {
                run_id: name.into(),
                prompt_id: "prompt".into(),
                created_at_ms: 123,
                latest_sequence: 47,
                status,
            },
        }
    }

    fn app<'a>(args: &'a Args, options: &'a TuiOptions) -> App<'a> {
        let board = Board {
            entries: vec![
                task("selected-run", OwnedRunStatus::Nonterminal, true),
                task("last-run", OwnedRunStatus::Completed, true),
            ],
            has_more: true,
            ..Board::default()
        };
        App {
            args,
            options,
            project: super::super::CapStdAgentWorkspace::open_selected(std::path::Path::new("."))
                .unwrap(),
            page: Page::Tasks,
            history: History::default(),
            board,
            journal: Journal::default(),
            reviews: Reviews::default(),
            commands: super::super::commands::Inbox::default(),
            editor: None,
            confirm: None,
            active: None,
            following: None,
            status: String::new(),
            scroll: 0,
            scroll_max: 0,
            help: false,
        }
    }

    fn no_project() -> Args {
        Args {
            state_dir: None,
            project: None,
            group: None,
            idempotency_key: None,
            json: false,
            command: Command::Hub,
        }
    }

    #[test]
    fn metadata_is_sanitized_and_page_boundary_uses_last_row() {
        let args = no_project();
        let opts = TuiOptions::default();
        let mut app = app(&args, &opts);
        let board = &mut app.board;
        let (heading, rows) = board.details(41);
        assert_eq!(heading, "Task center · Page 1 · l Older");
        assert_eq!(rows[0], "Control · nonterminal · seq 47");
        assert!(rows.iter().all(|s| width(s) <= 41));
        assert!(rows[1].contains("历史\\x1b[2J\\u{202e}"));
        assert!(!board.label(0, 30).unwrap().contains('\x1b'));
        board.next().unwrap();
        assert_eq!(board.pages[0].run_id, "last-run");
        assert_eq!(board.pages[0].created_at_ms, 123);
    }

    #[test]
    fn repeated_session_titles_keep_run_suffixes_visible_on_a_narrow_screen() {
        let mut board = Board::default();
        for id in ["rt1-23456789", "rt1-abcdef01", "异步作业编号"] {
            board
                .entries
                .push(task(id, OwnedRunStatus::Completed, true));
        }
        assert!(board.label(0, 20).unwrap().ends_with("456789"));
        assert!(board.label(1, 20).unwrap().ends_with("cdef01"));
        for i in 0..3 {
            assert!(width(&board.label(i, 20).unwrap()) <= 18);
        }
    }

    #[test]
    fn task_commands_cannot_start_a_job_and_confirmation_pins_selection() {
        let args = no_project();
        let opts = TuiOptions {
            dev: true,
            ..TuiOptions::default()
        };
        let mut app = app(&args, &opts);
        app.journal.resume = Some("unrelated".into());
        for ch in ['n', 'i', 'e', 'r', 'v', 'u', 'a', 'd'] {
            assert!(!app.key(Key::Char(ch), false).unwrap());
            assert!(app.active.is_none() && app.editor.is_none() && app.confirm.is_none());
        }
        app.key(Key::Char('c'), false).unwrap();
        assert!(app.confirm == Some(Action::CancelTask));
        let frame = app.frame((64, 16), false);
        assert_eq!(frame.lines().count(), 16);
        assert!(frame.contains("Cancel task?") && frame.contains("selected-run"));
        app.key(Key::Down, false).unwrap();
        assert!(app.confirm.is_none());
        assert_eq!(app.board.index, 0);
        app.key(Key::Down, false).unwrap();
        assert_eq!(app.key(Key::Char('c'), false), Err(CANNOT_CANCEL));
        app.board.entries[1] = task("observed", OwnedRunStatus::Nonterminal, false);
        assert_eq!(app.key(Key::Char('c'), false), Err(CANNOT_CANCEL));
        assert!(app.confirm.is_none());
    }

    #[test]
    fn failed_refresh_or_answer_clears_private_data() {
        let args = no_project();
        let opts = TuiOptions::default();
        for key in [Key::Enter, Key::Char('g'), Key::Char(']'), Key::Esc] {
            let mut app = app(&args, &opts);
            app.board.index = 1;
            app.journal.trace.push("Agent", "stale-private");
            assert!(app.key(key, false).is_err());
            assert!(app.board.entries.is_empty());
            assert!(app.board.pages.is_empty());
            assert!(app.journal.trace.is_empty());
            assert!(!app.frame((80, 24), false).contains("stale-private"));
        }
    }
}
