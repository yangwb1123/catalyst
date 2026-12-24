use super::{
    Action, Context, Control, Error, Input, Open, Result, RunExecutionGuard, RunStoreError,
    Service, Target,
    cancellation::Listener,
    digest,
    input::{Submission, valid_path},
};
use crate::{
    agent_workspace,
    local_runtime::LocalRuntimeReader,
    run_command::{self, AgentAccess, ControlRun, StartMode, StartOptions, StartOutput},
    run_provider,
    runtime_domain::{
        BeginRun, BeginRunDisposition, BeginRunWithPrompt, RUN_STORE_VERSION, RunExecution,
        RunInspection, RunProvider, RunRecoveryState,
    },
    state_path::unix_time_millis,
};
use serde_json::json;
use std::path::Path;

pub(super) struct Admission {
    pub bytes: Vec<u8>,
    pub execution: Option<(ControlRun, Listener)>,
}

fn acquire(db: &Path) -> Result<RunExecutionGuard> {
    RunExecutionGuard::try_acquire_local_hub(db).map_err(|error| match error {
        RunStoreError::Conflict { .. } => Error::Busy,
        other => Error::from(other),
    })
}

pub(super) fn admit(service: &Service, config: &Control, input: &Input) -> Result<Admission> {
    let action = input.action(config)?;
    let (db, _) = service.paths()?;
    match action {
        Action::Submit(job) => submit(service, config, input, &job),
        Action::Resume(target, seq) => {
            let guard = acquire(db)?;
            service
                .context(Open::Execute)?
                .resume(config, input, &target, seq, guard)
        }
        _ => Err(Error::InvalidRequest),
    }
}

impl Control {
    fn execution(&self, root: &Path, path: Option<&str>) -> Result<RunExecution> {
        let mode = match (&self.model, path) {
            (Some(_), None) => StartMode::Agent(AgentAccess::ReadOnly),
            (None, Some(p)) if valid_path(p) => StartMode::Deterministic,
            _ => return Err(Error::Conflict),
        };
        let workspace =
            agent_workspace::open(self.model.is_some(), root).map_err(|_| Error::Unavailable)?;
        let options = StartOptions {
            conversation_id: "",
            prompt_id: "",
            read_path: path.unwrap_or_default(),
            allowed_read_paths: &[],
            mode,
            model: self.model.as_deref(),
            response_format: None,
            max_output_tokens: 4096,
            output: StartOutput::JsonLines,
            max_turns: 8,
            max_tool_calls: 16,
        };
        run_command::execution_for_opened(&options, workspace.as_ref())
            .map_err(|_| Error::InvalidRequest)
    }

    fn preflight(&self) -> Result<()> {
        if self.model.is_some() {
            run_provider::preflight_agent(self.model.as_deref()).map_err(|_| Error::Unavailable)?;
        }
        Ok(())
    }
}

impl Control {
    fn seed(&self, project: &str, root: &Path, job: &Submission<'_>) -> Result<BeginRunWithPrompt> {
        let suffix = digest(project, job.key);
        Ok(BeginRunWithPrompt {
            run: BeginRun {
                v: RUN_STORE_VERSION,
                run_id: format!("rt1-{suffix}"),
                conversation_id: job.session.into(),
                prompt_id: format!("prompt-{suffix}"),
                project_id: project.into(),
                execution: self.execution(root, job.path)?,
                idempotency_key: format!("runtime-run-{suffix}"),
                created_at_ms: unix_time_millis(),
            },
            prompt_content: job.prompt.into(),
            prompt_idempotency_key: format!("runtime-prompt-{suffix}"),
        })
    }
}

// Terminal visibility precedes worker teardown. A retry can arrive during
// checkpoint or sidecar removal. Resolve both the Project and its seed with
// the same live snapshot rules as result, without opening a new writer.
fn submit(
    service: &Service,
    config: &Control,
    input: &Input,
    job: &Submission<'_>,
) -> Result<Admission> {
    let (db, root) = service.paths()?;
    let reader = LocalRuntimeReader::open(db, root)?;
    let request = config.seed(reader.project_id(), root, job)?;
    let id = &request.run.run_id;
    let execution = match reader.replay_local_run(&request) {
        Ok(_) => None,
        Err(RunStoreError::NotFound {
            entity: crate::runtime_domain::RunEntity::Run,
            ..
        }) => {
            drop(reader);
            let guard = acquire(db)?;
            config.preflight()?;
            service.context(Open::Execute)?.start(&request, guard)?
        }
        Err(e) => return Err(e.into()),
    };
    let data = json!({"conversation_id":job.session,"run_id":id,"replayed":execution.is_none()});
    Ok(Admission {
        bytes: super::response(&request.run.project_id, input, &data)?,
        execution,
    })
}

impl Context<'_> {
    fn start(
        &self,
        request: &BeginRunWithPrompt,
        guard: RunExecutionGuard,
    ) -> Result<Option<(ControlRun, Listener)>> {
        let id = &request.run.run_id;
        let listener = Listener::bind(self.db, id)?;
        // The key can have been committed since the initial snapshot.
        // The write transaction repeats all scope and replay checks.
        let seed = self.store.begin_local_run(&self.project, request)?;
        if seed.run.run_id != *id {
            return Err(Error::Conflict);
        }
        if seed.disposition == BeginRunDisposition::Replayed {
            return Ok(None);
        }
        let inspection = self.lookup(&Target {
            session: &request.run.conversation_id,
            run: id,
        })?;
        Ok(Some((self.prepare(guard, inspection, true)?, listener)))
    }

    fn resume(
        &self,
        config: &Control,
        input: &Input,
        target: &Target<'_>,
        seq: u64,
        guard: RunExecutionGuard,
    ) -> Result<Admission> {
        let inspection = self.lookup(target)?;
        if !matches!(inspection.recovery.state, RunRecoveryState::Incomplete)
            || inspection.events.last().map(|e| e.seq) != Some(seq)
        {
            return Err(Error::Conflict);
        }
        let path = match &inspection.run.execution.provider {
            RunProvider::DeterministicRead { path } => Some(path.as_str()),
            RunProvider::OpenAiAgent { dev: false, .. } => None,
            _ => return Err(Error::Conflict),
        };
        if inspection.run.execution != config.execution(&self.project.path, path)? {
            return Err(Error::Conflict);
        }
        config.preflight()?;
        let listener = Listener::bind(self.db, target.run)?;
        let run = self.prepare(guard, inspection, false)?;
        let data =
            json!({"conversation_id":target.session,"run_id":target.run,"after_sequence":seq});
        Ok(Admission {
            bytes: super::response(&self.project.id, input, &data)?,
            execution: Some((run, listener)),
        })
    }

    fn prepare(
        &self,
        guard: RunExecutionGuard,
        inspection: RunInspection,
        fresh: bool,
    ) -> Result<ControlRun> {
        run_command::prepare_control_run(
            self.store.clone(),
            guard,
            &self.project,
            inspection,
            fresh,
        )
        .map_err(|_| Error::InvalidState)
    }
}
