//! Reuse project-scoped Hub lookups and validated Run journals. Never fall
//! back to the global history when a session or checkpoint is missing.
use super::log::Trace;
use crate::{
    args::{Args, Command, SessionCommand},
    hub_command,
    hub_output::OutputKind,
    local_runtime::run_history,
    runtime_domain::{Conversation, RunProvider, RunRecord, RunRecoveryState, WorkspaceIdentity},
};

const FAILURE: &str = "Cannot read local Hub. Check the project and state directory.";
pub(super) type Result<T> = std::result::Result<T, &'static str>;

#[derive(Default)]
pub(super) struct History {
    pub sessions: Vec<Conversation>,
    pub runs: Vec<RunRecord>,
    pub session: usize,
    pub run: usize,
}

#[derive(Default)]
pub(super) struct Journal {
    pub trace: Trace,
    pub latest_sequence: u64,
    pub resume: Option<String>,
    pub resume_hint: Option<&'static str>,
    pub local: bool,
    pub title: String,
}

fn query(args: &Args, command: SessionCommand) -> Result<OutputKind> {
    let input = Args {
        state_dir: args.state_dir.clone(),
        project: args.project.clone(),
        command: Command::Session(command),
        idempotency_key: None,
        json: true,
        group: None,
    };
    hub_command::execute(&input)
        .map(|v| v.kind)
        .map_err(|_| FAILURE)
}

pub(super) fn new_session(args: &Args, title: String) -> Result<String> {
    match query(args, SessionCommand::New { title })? {
        OutputKind::SessionCreated { session } => Ok(session.id),
        _ => Err(FAILURE),
    }
}

impl History {
    pub fn selected(&self) -> Option<&Conversation> {
        self.sessions.get(self.session)
    }

    pub fn refresh(&mut self, args: &Args, selected: Option<&str>) -> Result<()> {
        let OutputKind::Sessions { mut sessions, .. } = query(args, SessionCommand::List)? else {
            return Err(FAILURE);
        };
        sessions.sort_by_key(|s| std::cmp::Reverse(s.updated_at_ms));
        let preferred = selected.or_else(|| self.selected().map(|s| s.id.as_str()));
        self.session = sessions
            .iter()
            .position(|s| Some(s.id.as_str()) == preferred)
            .unwrap_or(0);
        self.sessions = sessions;
        self.load_runs(args)
    }

    pub fn load_runs(&mut self, args: &Args) -> Result<()> {
        self.runs.clear();
        self.run = 0;
        let Some(s) = self.selected() else {
            return Ok(());
        };
        let mut runs = run_history(args)
            .map_err(|_| FAILURE)?
            .list_runs(Some(&s.id), 50)
            .map_err(|_| FAILURE)?;
        runs.sort_by_key(|r| std::cmp::Reverse(r.created_at_ms));
        self.runs = runs;
        Ok(())
    }

    pub fn journal(&self, args: &Args, all: bool) -> Result<Journal> {
        let mut result = Journal::default();
        let Some(session) = self.selected() else {
            return Ok(result);
        };
        if all {
            let recent = &self.runs[..self.runs.len().min(4)];
            if recent.len() < self.runs.len() {
                result.trace.push(
                    "History",
                    "Last four runs · open Runs to browse earlier entries",
                );
            }
            for run in recent.iter().rev() {
                append(args, &mut result, &run.run_id, Scope::Session(&session.id))?;
            }
            result.title.clone_from(&session.title);
        } else if let Some(run) = self.runs.get(self.run) {
            append(args, &mut result, &run.run_id, Scope::Session(&session.id))?;
        }
        Ok(result)
    }
}

pub fn review_run(args: &Args, id: &str, identity: &WorkspaceIdentity) -> Result<Journal> {
    let mut result = Journal::default();
    append(args, &mut result, id, Scope::Review(identity))?;
    Ok(result)
}

#[derive(Clone, Copy)]
enum Scope<'a> {
    Session(&'a str),
    Review(&'a WorkspaceIdentity),
}

impl Scope<'_> {
    fn matches(&self, run: &RunRecord) -> bool {
        match self {
            Self::Session(session) => *session == run.conversation_id,
            Self::Review(expected) => matches!(&run.execution.provider,
                RunProvider::OpenAiAgent{dev:true,workspace_identity:Some(actual),..}
                | RunProvider::OpenAiAgentJsonSchema{dev:true,workspace_identity:Some(actual),..}
                if actual==*expected),
        }
    }
}

fn append(args: &Args, result: &mut Journal, id: &str, scope: Scope<'_>) -> Result<()> {
    let inspection = run_history(args)
        .map_err(|_| FAILURE)?
        .inspect_run(id)
        .map_err(|_| FAILURE)?;
    let run = &inspection.run;
    if run.run_id != id || !scope.matches(run) {
        return Err(FAILURE);
    }
    result.title.clone_from(&run.run_id);
    result.resume = None;
    result.resume_hint = None;
    result.local = matches!(
        run.execution.provider,
        RunProvider::DeterministicRead { .. }
    );
    let empty = inspection.events.is_empty();
    result.latest_sequence = inspection.events.last().map_or(0, |event| event.seq);
    for event in inspection.events {
        let row = serde_json::to_value(event).map_err(|_| FAILURE)?;
        result.trace.event(&row);
    }
    let eligibility = may_resume(
        args,
        id,
        &run.execution.provider,
        matches!(scope, Scope::Review(_)),
    );
    match inspection.recovery.state {
        RunRecoveryState::Incomplete if empty => result
            .trace
            .push("Blocked", "Incomplete · no journal entry to resume"),
        RunRecoveryState::Incomplete if eligibility.is_ok() => {
            result
                .trace
                .push("Stopped", "Incomplete · r to review resume request");
            result.resume = Some(id.to_string());
        }
        RunRecoveryState::Incomplete => {
            let reason = eligibility.err().unwrap_or("Unavailable");
            result.resume_hint = Some(reason);
            result.trace.push("Blocked", reason);
        }
        RunRecoveryState::PendingTool { .. } => result
            .trace
            .push("Blocked", "Uncertain tool effect · inspect before recovery"),
        RunRecoveryState::Terminal { .. } => {}
    }
    Ok(())
}

fn may_resume(args: &Args, run_id: &str, provider: &RunProvider, private: bool) -> Result<()> {
    if crate::local_runtime::is_task_id(run_id) {
        return Err("Control tasks require runtime resume --after-sequence");
    }
    let (endpoint, model, dev) = match provider {
        RunProvider::DeterministicRead { .. } => return Ok(()),
        RunProvider::OpenAiResponses { endpoint, model } => (endpoint, model, false),
        RunProvider::OpenAiAgent {
            endpoint,
            model,
            dev,
            ..
        }
        | RunProvider::OpenAiAgentJsonSchema {
            endpoint,
            model,
            dev,
            ..
        } => (endpoint, model, *dev),
    };
    crate::run_provider::require_endpoint(endpoint)?;
    let Command::Tui(options) = &args.command else {
        return Err(FAILURE);
    };
    if options
        .model
        .as_deref()
        .unwrap_or(crate::run_provider::DEFAULT_MODEL)
        != model
    {
        return Err("model selection changed · reopen tui with the recorded --model");
    }
    if dev && !private {
        return Err("In-place dev run · use the original run resume CLI");
    }
    if dev && !options.dev {
        return Err("Use tui --dev to resume a private run");
    }
    Ok(())
}
