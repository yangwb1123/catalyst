use super::{
    Action, App, CapStdAgentWorkspace, Compose, Journal, Page, Patch, Result, diff, field,
    job::{Event, Job},
};
use crate::changes::Review;
use serde_json::Value;
use std::{process::Command, time::Instant};

#[cfg(test)]
mod approvals;

#[derive(Clone, Copy)]
pub(super) enum Task {
    Agent { edit: bool },
    Resume,
    List(Option<&'static str>),
    Preview,
    ListCommands(Option<&'static str>),
    PreviewCommand,
    Decide(Action),
}
impl Task {
    fn stream(&self) -> bool {
        matches!(self, Self::Agent { .. } | Self::Resume)
    }
}

pub(super) struct Active {
    job: Job,
    task: Task,
    // Held until the resume child has been reaped, even during shutdown.
    _guard: Option<Review>,
    started: Instant,
    response: Option<Value>,
    session: Option<String>,
    checkpoint: Option<Value>,
    gate: Option<String>,
    checking: bool,
}

impl Active {
    pub fn label(&self) -> String {
        let name = match self.task {
            Task::Agent { edit: false } => "Asking",
            Task::Agent { edit: true } if self.checking => "Checking project",
            Task::Agent { edit: true } => "Editing copy",
            Task::Resume => "Resuming",
            Task::List(_) => "Loading reviews",
            Task::Preview => "Checking patch",
            Task::ListCommands(_) => "Loading commands",
            Task::PreviewCommand => "Checking command",
            Task::Decide(action) => action.verb(),
        };
        let suffix = if matches!(self.task, Task::Decide(_)) {
            ""
        } else {
            " · Ctrl+C stop"
        };
        format!("{name} · {}s{suffix}", self.started.elapsed().as_secs())
    }

    fn row(&mut self, journal: &mut Journal, row: Value) {
        if !self.task.stream() {
            self.response = Some(row);
            return;
        }
        match field(&row, "type") {
            "agent_checkpoint" => self.checkpoint = Some(row),
            "agent_started" => {
                self.session = row["session_id"].as_str().map(String::from);
                field(&row, "run_id").clone_into(&mut journal.title);
                if let Some(cp) = &mut self.checkpoint {
                    cp["run_id"] = row["run_id"].clone();
                }
            }
            "agent_acceptance" => {
                self.checking = false;
                self.gate = Some(field(&row, "status").to_owned());
                journal.trace.event(&row);
            }
            _ => journal.trace.event(&row),
        }
    }
}

impl App<'_> {
    pub(super) fn launch(
        &mut self,
        task: Task,
        words: &[&str],
        input: Option<String>,
        guard: Option<Review>,
    ) -> Result<()> {
        if self.active.is_some() {
            return Err("Another job is active");
        }
        self.verify_project()?;
        // A package replacement between preview and confirmation must not
        // switch the CLI implementation under the operator's decision.
        #[cfg(target_os = "linux")]
        let mut cmd = Command::new("/proc/self/exe");
        #[cfg(not(target_os = "linux"))]
        let mut cmd = Command::new(std::env::current_exe().map_err(|_| "CLI binary unavailable")?);
        cmd.arg("--json");
        if let Some(dir) = &self.args.state_dir {
            cmd.arg("--state-dir").arg(dir);
        }
        let private = guard.as_ref().map(Review::workspace);
        let root = private
            .as_ref()
            .map(CapStdAgentWorkspace::canonical_path)
            .or(self.args.project.as_deref());
        cmd.arg("-C").arg(root.ok_or("No project")?).args(words);
        let job = Job::start(cmd, input).map_err(|_| "Could not start local command")?;
        self.active = Some(Active {
            task,
            job,
            _guard: guard,
            started: Instant::now(),
            response: None,
            session: None,
            checkpoint: None,
            gate: None,
            checking: false,
        });
        self.status.clear();
        Ok(())
    }

    pub(super) fn start_agent(&mut self, kind: Compose, prompt: String) -> Result<()> {
        let edit = kind == Compose::Edit;
        let mut words = vec!["agent"];
        let model = self.options.model.clone();
        if let Some(name) = &model {
            words.extend(["--model", name]);
        }
        let session = self.history.selected().map(|s| s.id.clone());
        if edit {
            if !self.options.dev {
                return Err("Private edits require --dev");
            }
            words.extend(["--dev", "--review"]);
            if self.options.accept {
                words.push("--accept");
            }
        } else if let Some(id) = &session {
            words.extend(["--session", id]);
        }
        words.push("-");
        self.launch(Task::Agent { edit }, &words, Some(prompt), None)?;
        self.page = Page::Sessions;
        self.journal = Journal::default();
        self.journal.title = if edit {
            "New private review"
        } else {
            "Starting agent"
        }
        .into();
        self.scroll = usize::MAX;
        Ok(())
    }

    fn review_command(&self) -> &'static str {
        if self.page == Page::Approvals {
            "approvals"
        } else {
            "changes"
        }
    }

    pub(super) fn list_reviews(&mut self, receipt: Option<&'static str>) -> Result<()> {
        self.reviews.loaded = false;
        self.reviews.showing_run = false;
        self.scroll = 0;
        self.launch(
            Task::List(receipt),
            &[self.review_command(), "list"],
            None,
            None,
        )
    }

    pub(super) fn preview(&mut self) -> Result<()> {
        if self.page == Page::Approvals
            && (!self.reviews.loaded
                || !self
                    .reviews
                    .selected()
                    .is_some_and(|row| row["status"] == "awaiting_approval"))
        {
            return Err("Select a waiting approval · g Refresh");
        }
        let id = self
            .reviews
            .id()
            .ok_or("Select a review checkpoint")?
            .to_owned();
        self.reviews.patch = None;
        self.launch(
            Task::Preview,
            &[self.review_command(), "show", &id, "--patch"],
            None,
            None,
        )
    }

    pub(super) fn execute(&mut self, action: Action) -> Result<()> {
        if matches!(action, Action::ApproveCommand | Action::RejectCommand) {
            return self.decide_command(action);
        }
        if action == Action::CancelTask {
            return self.cancel_selected_task();
        }
        if action == Action::Resume {
            let run = self
                .journal
                .resume
                .clone()
                .ok_or("Select an incomplete run")?;
            let guard = if self.page == Page::Reviews {
                let id = self.reviews.id().ok_or("Select a pending review")?;
                Some(Review::for_run(self.args, id, &run, true)?)
            } else {
                None
            };
            self.launch(Task::Resume, &["run", "resume", &run], None, guard)?;
            self.journal.resume = None;
            self.journal.trace.resuming();
            self.scroll = usize::MAX;
            return Ok(());
        }
        let patch = &self.checked_patch(action)?.data;
        let id = field(patch, "checkpoint_id").to_owned();
        let sha = field(patch, "patch_sha256").to_owned();
        let command = if action.is_approval() {
            "approvals"
        } else {
            "changes"
        };
        self.launch(
            Task::Decide(action),
            &[command, action.verb(), &id, "--confirm", &sha],
            None,
            None,
        )
    }

    pub(super) fn stop(&mut self) {
        if let Some(active) = &mut self.active {
            if matches!(active.task, Task::Decide(_)) {
                self.status = "Waiting for the decision".into();
            } else {
                active.job.cancel();
                self.status = "Cancellation requested".into();
            }
        }
    }

    pub(super) fn poll(&mut self) -> bool {
        let mut changed = false;
        for _ in 0..128 {
            let Some(active) = &mut self.active else {
                break;
            };
            let Some(event) = active.job.poll() else {
                break;
            };
            changed = true;
            match event {
                Event::Row(row) => {
                    if self.options.accept
                        && row["type"] == "run_finished"
                        && row["outcome"]["status"] == "completed"
                    {
                        active.checking = true;
                    }
                    active.row(&mut self.journal, row);
                }
                Event::End { code, error } => {
                    if let Some(done) = self.active.take()
                        && let Err(reason) = self.finish(done, code, error.as_deref())
                    {
                        self.message(reason);
                    }
                    break;
                }
            }
        }
        changed
    }

    fn finish(&mut self, mut done: Active, code: Option<i32>, error: Option<&str>) -> Result<()> {
        if done.task.stream() {
            self.end_run(&mut done, code, error)?;
            return Ok(());
        }
        if let Err(reason) = self.verify_project() {
            self.reviews = super::Reviews::default();
            self.commands = super::commands::Inbox::default();
            return Err(reason);
        }
        if self.page == Page::Commands {
            return self.finish_command(done.task, code, error, done.response);
        }
        if code != Some(0) {
            self.reviews.patch = None;
            if self.page == Page::Approvals {
                self.reviews.loaded = false;
            }
            if let Task::List(receipt) = done.task {
                self.reviews.entries.clear();
                if let Some(label) = receipt {
                    self.status = format!("{label} · Refresh failed · g Retry");
                    return Ok(());
                }
            }
            self.message(error.unwrap_or("Review unavailable"));
            return Ok(());
        }
        let mut data = done.response.take().ok_or("Missing review response")?;
        if let Task::List(receipt) = done.task {
            self.install_list(&mut data)?;
            if let Some(label) = receipt {
                self.status = label.into();
            }
            return Ok(());
        }
        self.finish_patch(done.task, data)
    }

    fn finish_patch(&mut self, task: Task, mut data: Value) -> Result<()> {
        let selected = self.reviews.selected().ok_or("Select a checkpoint")?;
        if data["checkpoint_id"].as_str() != self.reviews.id() {
            return Err("Checkpoint selection changed");
        }
        if let Task::Decide(action) = task {
            let patch = self.reviews.patch.take().ok_or("Missing patch")?;
            if data["patch_sha256"] != patch.data["patch_sha256"] {
                return Err("Patch digest changed");
            }
            if action.is_approval() {
                let message = approval_receipt(action, &data)?;
                return self.list_reviews(Some(message));
            }
            data["patch"] = patch.data["patch"].clone();
            self.status = match action {
                Action::Apply => "Applied",
                Action::Undo => "Undone",
                _ => "Discarded",
            }
            .into();
        } else {
            if self.page == Page::Approvals
                && (data["status"] != "awaiting_approval"
                    || selected["patch_sha256"] != data["patch_sha256"])
            {
                self.reviews.loaded = false;
                return Err("Approval changed · g Refresh");
            }
            self.status = "Confirm only a reviewed patch".into();
        }
        self.install_patch(data);
        Ok(())
    }

    fn install_list(&mut self, data: &mut Value) -> Result<()> {
        let previous = self.reviews.id().map(str::to_owned);
        let inbox = self.page == Page::Approvals;
        if inbox && data["type"] != "approval_list" {
            return Err("Invalid approval list");
        }
        let rows = data["checkpoints"]
            .as_array_mut()
            .ok_or("Invalid checkpoint list")?;
        self.reviews.entries = std::mem::take(rows);
        self.reviews.truncated = data["truncated"] == true;
        self.reviews.loaded = true;
        self.reviews.index = self
            .reviews
            .entries
            .iter()
            .position(|v| v["checkpoint_id"].as_str() == previous.as_deref())
            .unwrap_or(0);
        self.status = if self.reviews.truncated {
            "Partial list · 1024 checkpoints"
        } else if inbox {
            "g Refresh · 3 Reviews for all checkpoints"
        } else if self.reviews.entries.is_empty() {
            "No checkpoints for this project"
        } else {
            "Select a checkpoint"
        }
        .into();
        Ok(())
    }

    fn install_patch(&mut self, data: Value) {
        let partial = diff::is_partial(&data);
        if let Some(item) = self.reviews.entries.get_mut(self.reviews.index) {
            for key in ["status", "acceptance", "patch_sha256", "run_id"] {
                item[key] = data[key].clone();
            }
        }
        self.reviews.patch = Some(Patch {
            data,
            width: 0,
            lines: Vec::new(),
            partial,
        });
        self.scroll = 0;
    }

    fn end_run(&mut self, done: &mut Active, code: Option<i32>, error: Option<&str>) -> Result<()> {
        let mut label = "Run completed";
        if let Some(cp) = done.checkpoint.take() {
            self.page = Page::Reviews;
            self.reviews.entries.insert(0, cp);
            self.reviews.index = 0;
            self.reviews.showing_run = true;
            label = "Review ready · Enter for diff";
        } else if let Task::Agent { edit: false } = done.task {
            self.history.refresh(self.args, done.session.as_deref())?;
        }
        if code == Some(0) {
            self.status = label.into();
        } else {
            if matches!(done.task, Task::Resume) {
                self.journal.trace.push(
                    "Stopped",
                    "Resume stopped · refresh with g and inspect the Run before retrying",
                );
            }
            self.message(error.unwrap_or("Run stopped"));
        }
        if let Some(gate) = &done.gate {
            self.status = format!("Gate {gate} · {}", self.status);
        }
        Ok(())
    }
}

fn approval_receipt(action: Action, data: &Value) -> Result<&'static str> {
    match (action, field(data, "status"), data["replayed"].as_bool()) {
        (Action::Request, "awaiting_approval", Some(false)) => {
            Ok("Approval requested · 5 Approvals")
        }
        (Action::Approve, "applied", Some(false)) => {
            Ok("Approved and applied · 3 Reviews for undo")
        }
        (Action::Reject, "rejected", Some(false)) => Ok("Rejected"),
        (Action::Request, "awaiting_approval", Some(true)) => Ok("Already requested"),
        (Action::Approve, "applied", Some(true)) => Ok("Already approved and applied"),
        (Action::Reject, "rejected", Some(true)) => Ok("Already rejected"),
        _ => Err("Check the current approval status · g Refresh"),
    }
}
