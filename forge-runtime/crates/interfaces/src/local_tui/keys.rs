use super::{Action, App, Compose, Editor, Journal, Page, Result, field, history, terminal::Key};
use crate::{args, changes::Review};

impl App<'_> {
    pub(super) fn key(&mut self, key: Key, small: bool) -> Result<bool> {
        if self.active.is_some() {
            self.active_key(&key);
            return Ok(false);
        }
        if small {
            return Ok(matches!(key, Key::Ctrl('c' | 'd') | Key::Char('q')));
        }
        if self.help {
            self.help = false;
            return Ok(false);
        }
        if let Some(action) = self.confirm.take() {
            self.answer(action, &key)?;
            return Ok(false);
        }
        if self.editor.is_some() {
            self.edit(key)?;
            return Ok(false);
        }
        self.navigate(&key)
    }

    fn navigate(&mut self, key: &Key) -> Result<bool> {
        match key {
            Key::Ctrl('c' | 'd') | Key::Char('q') => return Ok(true),
            Key::PageUp => self.scroll_by(-8),
            Key::PageDown => self.scroll_by(8),
            Key::Home => self.scroll = 0,
            Key::End => self.scroll = usize::MAX,
            Key::Char('f') | Key::Esc if self.following.is_some() => self.close_follow()?,
            _ if self.following.is_some() => {}
            Key::Char('f') if self.page == Page::Runs => self.start_follow()?,
            Key::Char('?') => self.help = true,
            Key::Char('1') => self.switch(Page::Sessions)?,
            Key::Char('2') => self.switch(Page::Runs)?,
            Key::Char('3') => self.switch(Page::Reviews)?,
            Key::Char('4') => self.switch(Page::Tasks)?,
            Key::Char('5') => self.switch(Page::Approvals)?,
            Key::Char('6') => self.switch(Page::Commands)?,
            Key::Tab | Key::Right => self.cycle(false)?,
            Key::BackTab | Key::Left => self.cycle(true)?,
            _ if self.reviews.patch.is_some() => self.patch_key(key)?,
            Key::Up | Key::Char('k') => self.select(-1)?,
            Key::Down | Key::Char('j') => self.select(1)?,
            _ if self.page == Page::Commands => self.command_key(key)?,
            _ if self.page == Page::Tasks => self.task_key(key)?,
            Key::Char('g') => self.switch(self.page)?,
            Key::Enter if self.page == Page::Approvals => self.preview()?,
            _ if self.page == Page::Approvals => {}
            Key::Char('r') => self.request(Action::Resume)?,
            Key::Char('v') if self.page == Page::Reviews => self.view_run()?,
            Key::Enter if self.page == Page::Reviews => self.preview()?,
            Key::Enter if self.page == Page::Runs => self.load()?,
            Key::Char('n') => self.compose(Compose::Title)?,
            Key::Char('e') => self.compose(Compose::Edit)?,
            Key::Char('i') | Key::Enter => self.compose(Compose::Ask)?,
            _ => {}
        }
        Ok(false)
    }

    fn answer(&mut self, action: Action, key: &Key) -> Result<()> {
        if matches!(key, Key::Char('y' | 'Y')) {
            self.execute(action)?;
        } else {
            self.status = "Cancelled · no action taken".into();
        }
        Ok(())
    }

    fn active_key(&mut self, key: &Key) {
        match key {
            Key::Ctrl('c') => self.stop(),
            Key::PageUp => self.scroll_by(-8),
            Key::PageDown => self.scroll_by(8),
            _ => {}
        }
    }

    fn cycle(&mut self, reverse: bool) -> Result<()> {
        self.switch(match (self.page, reverse) {
            (Page::Sessions, false) | (Page::Reviews, true) => Page::Runs,
            (Page::Runs, false) | (Page::Tasks, true) => Page::Reviews,
            (Page::Reviews, false) | (Page::Approvals, true) => Page::Tasks,
            (Page::Tasks, false) | (Page::Commands, true) => Page::Approvals,
            (Page::Approvals, false) | (Page::Sessions, true) => Page::Commands,
            _ => Page::Sessions,
        })
    }

    fn switch(&mut self, page: Page) -> Result<()> {
        if (self.page == Page::Approvals) != (page == Page::Approvals) {
            self.reviews = super::Reviews::default();
        }
        self.reviews.patch = None;
        self.reviews.showing_run = false;
        self.commands = super::commands::Inbox::default();
        self.page = page;
        self.board = super::board::Board::default();
        self.status = "Ready".into();
        self.journal = Journal::default();
        if matches!(page, Page::Reviews | Page::Approvals) {
            return self.list_reviews(None);
        }
        if page == Page::Tasks {
            return self.refresh_tasks();
        }
        if page == Page::Commands {
            return self.list_commands(None);
        }
        self.history.refresh(self.args, None)?;
        self.load()
    }

    fn select(&mut self, amount: isize) -> Result<()> {
        if self.commands.preview.is_some() {
            self.scroll_by(amount);
            return Ok(());
        }
        let history = &mut self.history;
        let change = |index: usize, len: usize| {
            index
                .saturating_add_signed(amount)
                .min(len.saturating_sub(1))
        };
        self.status = "Ready".into();
        self.journal = Journal::default();
        match self.page {
            Page::Sessions => {
                history.session = change(history.session, history.sessions.len());
                history.load_runs(self.args)?;
            }
            Page::Runs => history.run = change(history.run, history.runs.len()),
            Page::Commands => {
                self.commands.index = change(self.commands.index, self.commands.len());
                self.scroll = 0;
                return Ok(());
            }
            Page::Tasks => {
                self.board.index = change(self.board.index, self.board.entries.len());
                self.scroll = 0;
                return Ok(());
            }
            Page::Reviews | Page::Approvals => {
                self.reviews.index = change(self.reviews.index, self.reviews.entries.len());
                self.reviews.showing_run = false;
                self.scroll = 0;
                return Ok(());
            }
        }
        self.load()
    }

    fn compose(&mut self, kind: Compose) -> Result<()> {
        if kind == Compose::Edit && !self.options.dev {
            return Err("Start tui --dev to edit a private copy");
        }
        if kind == Compose::Ask && self.page == Page::Reviews {
            return Err("Select a project session first · 1 Sessions");
        }
        self.editor = Some(Editor::new(kind));
        self.status = match kind {
            Compose::Title => "Name this project session",
            Compose::Ask => "Provider gets history incl. unseen prompts · local plaintext",
            Compose::Edit => "New session · same-user shell · provider access · no sandbox",
        }
        .into();
        Ok(())
    }

    fn edit(&mut self, key: Key) -> Result<()> {
        let Some(editor) = self.editor.as_mut() else {
            return Ok(());
        };
        match key {
            Key::Esc | Key::Ctrl('c') => {
                self.editor = None;
                self.status = "Cancelled".into();
            }
            Key::Enter => {
                if args::validate_prompt(&editor.value).is_err() {
                    return Err("Enter a non-empty message");
                }
                let value = editor.value.clone();
                match editor.kind {
                    Compose::Title => {
                        let id = history::new_session(self.args, value)?;
                        self.editor = None;
                        self.page = Page::Sessions;
                        self.history.refresh(self.args, Some(&id))?;
                        self.load()?;
                        self.status = "Session created".into();
                    }
                    kind => {
                        self.start_agent(kind, value)?;
                        self.editor = None;
                    }
                }
            }
            _ => editor.key(key)?,
        }
        Ok(())
    }

    fn patch_key(&mut self, key: &Key) -> Result<()> {
        match key {
            Key::Up | Key::Char('k') => self.scroll_by(-1),
            Key::Down | Key::Char('j') => self.scroll_by(1),
            Key::Char('g') => self.preview()?,
            Key::Esc => {
                self.reviews.patch = None;
                self.scroll = usize::MAX;
                self.status = "Closed diff".into();
            }
            Key::Char('a') => {
                let waiting = self
                    .reviews
                    .patch
                    .as_ref()
                    .is_some_and(|p| p.data["status"] == "awaiting_approval");
                self.request(if waiting {
                    Action::Approve
                } else {
                    Action::Apply
                })?;
            }
            Key::Char('p') => self.request(Action::Request)?,
            Key::Char('x') => self.request(Action::Reject)?,
            Key::Char('d') => self.request(Action::Discard)?,
            Key::Char('u') => self.request(Action::Undo)?,
            _ => {}
        }
        Ok(())
    }

    fn view_run(&mut self) -> Result<()> {
        self.verify_project()?;
        let row = self.reviews.selected().ok_or("Select a checkpoint")?;
        let run = row["run_id"]
            .as_str()
            .ok_or("No linked run for this checkpoint")?;
        let review = Review::for_run(self.args, field(row, "checkpoint_id"), run, false)?;
        self.journal =
            history::review_run(self.args, run, review.workspace().workspace_identity())?;
        self.reviews.showing_run = true;
        self.scroll = usize::MAX;
        self.status = "Linked run · Enter to review patch".into();
        Ok(())
    }

    fn request(&mut self, action: Action) -> Result<()> {
        if action == Action::Resume {
            if self.journal.resume.is_none() {
                return Err(self
                    .journal
                    .resume_hint
                    .unwrap_or("Select an incomplete run with no uncertain tool effects"));
            }
            if self.page == Page::Reviews
                && (!self.options.dev
                    || !self.reviews.showing_run
                    || !self
                        .reviews
                        .selected()
                        .is_some_and(|r| r["status"] == "pending"))
            {
                return Err("Resuming a pending private run requires tui --dev and V");
            }
        } else {
            self.checked_patch(action)?;
        }
        self.confirm = Some(action);
        Ok(())
    }

    pub(super) fn checked_patch(&self, action: Action) -> Result<&super::Patch> {
        let patch = self.reviews.patch.as_ref().ok_or("Open a patch first")?;
        if !self.options.dev {
            return Err("Start tui --dev to decide a patch");
        }
        if patch.partial {
            return Err("Incomplete preview · inspect the full patch using the changes CLI");
        }
        if action.is_approval() && field(&patch.data, "patch").is_empty() {
            return Err("An approval needs a nonempty patch");
        }
        let required = match action {
            Action::Approve | Action::Reject => "awaiting_approval",
            Action::Apply | Action::Discard | Action::Request if self.page == Page::Reviews => {
                "pending"
            }
            Action::Undo if self.page == Page::Reviews => "applied",
            _ => return Err("Action unavailable in this view"),
        };
        if patch.data["status"] != required {
            return Err("Action unavailable for this checkpoint");
        }
        let digest = field(&patch.data, "patch_sha256");
        if Some(field(&patch.data, "checkpoint_id")) != self.reviews.id()
            || digest.len() != 64
            || !digest.bytes().all(|c| c.is_ascii_hexdigit())
        {
            return Err("Select the checkpoint again");
        }
        Ok(patch)
    }
}
