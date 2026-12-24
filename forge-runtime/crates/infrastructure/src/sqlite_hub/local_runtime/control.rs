//! Scope checks for the local controller. Authorization belongs to the same
//! transaction as each write, including an idempotent replay.
use crate::runtime_domain::{
    OwnedRunStatus, OwnedRunSummary, RunInspection, RunOutcome, RunRecoveryState,
};
use rusqlite::{Connection, OptionalExtension, Transaction, params};

use super::{check_project, check_session, not_found_conversation, project_path, read_error};
use crate::{
    runtime_domain::{
        BeginRunResult, BeginRunWithPrompt, CURRENT_AGENT_TOOLSET_VERSION, Conversation,
        ConversationScope, HubEntity, HubStoreError, MAX_HUB_ENTITY_ID_BYTES,
        MAX_PROMPT_CONTENT_BYTES, Project, PromptRecord, RunEntity, RunExecution, RunProvider,
        RunStoreError,
    },
    sqlite_hub::{
        SqliteHubStore, SqliteHubStoreOpenMode, run_error_from_hub, run_seed, run_write,
        run_writeback, schema, unavailable, write, write_error,
    },
};

#[cfg(test)]
mod tests;

// Same UTF-8 bounds as the application Hub and Run services.
const MAX_KEY_BYTES: usize = 256;

impl SqliteHubStore {
    /// Create or replay a local, ownerless session in a registered Project.
    ///
    /// # Errors
    /// Rejects a stale Project, hidden session, invalid input, conflicting key
    /// or inaccessible writable Hub.
    pub fn create_local_session(
        &self,
        project: &Project,
        title: &str,
        key: &str,
    ) -> Result<Conversation, HubStoreError> {
        if title.trim().is_empty()
            || title.len() > super::pages::MAX_TITLE_BYTES
            || title.chars().any(char::is_control)
            || !valid_key(key)
        {
            return Err(invalid_session("invalid local session title or key"));
        }
        let mut connection = self.local_writer()?;
        let tx = write::begin(&mut connection)?;
        verify_project(&tx, project)?;
        let session = write::create_conversation_locked(
            &tx,
            &ConversationScope::Project(project.id.clone()),
            title,
            key,
        )?;
        // A matching key on a shared session does not confer local access.
        // Do not return a hidden identifier to the caller on a key collision.
        verify_session_id(&tx, &project.id, &session.id).map_err(|error| match error {
            HubStoreError::NotFound { .. } => {
                invalid_session("local session key conflicts with existing data")
            }
            other => other,
        })?;
        tx.commit()
            .map_err(|e| write_error(HubEntity::Conversation, e))?;
        Ok(session)
    }

    /// Atomically seed one local user Prompt, Run and initial journal events.
    /// Only a newly created seed is eligible for initial execution.
    ///
    /// # Errors
    /// Rejects invalid input, non-local sessions, incompatible replays and
    /// failures to persist the complete seed.
    pub fn begin_local_run(
        &self,
        project: &Project,
        request: &BeginRunWithPrompt,
    ) -> Result<BeginRunResult, RunStoreError> {
        validate_request(&project.id, request)?;
        let mut connection = self.local_writer().map_err(run_error_from_hub)?;
        run_seed::begin_checked(&mut connection, request, |tx| {
            verify_session(tx, project, &request.run.conversation_id)
        })
    }

    /// Write the completed assistant response once, rechecking local ownership
    /// after the model call in the same transaction as the Prompt and changes.
    ///
    /// # Errors
    /// Rejects inaccessible or mismatched bindings, invalid completion evidence
    /// and responses outside the local Prompt bounds.
    pub fn reconcile_local_assistant(
        &self,
        project: &Project,
        conversation_id: &str,
        run_id: &str,
    ) -> Result<PromptRecord, RunStoreError> {
        let mut connection = self.local_writer().map_err(run_error_from_hub)?;
        let tx = run_write::immediate(&mut connection)?;
        verify_session(&tx, project, conversation_id).map_err(run_seed::from_hub)?;
        verify_run(&tx, &project.id, conversation_id, run_id).map_err(run_seed::from_hub)?;
        let prompt = run_writeback::reconcile_locked(&tx, run_id, |run, answer| {
            if !valid_execution(&run.execution)
                || answer.trim().is_empty()
                || answer.len() > MAX_PROMPT_CONTENT_BYTES
            {
                return Err(RunStoreError::Conflict {
                    entity: RunEntity::Run,
                    message: "invalid local Run completion".into(),
                });
            }
            Ok(())
        })?;
        tx.commit()
            .map_err(schema::sqlite_error)
            .map_err(run_error_from_hub)?;
        Ok(prompt)
    }

    /// Check a local Project session and, if specified, its Run and user Prompt
    /// in a fresh snapshot. No authorization is cached between calls.
    ///
    /// # Errors
    /// Rejects invalid or hidden bindings and unavailable Hub state.
    pub fn check_local_scope(
        &self,
        project: &Project,
        conversation_id: &str,
        run_id: Option<&str>,
    ) -> Result<(), HubStoreError> {
        self.local_snapshot(|tx| {
            verify_session(tx, project, conversation_id)?;
            if let Some(id) = run_id {
                verify_run(tx, &project.id, conversation_id, id)?;
            }
            Ok(())
        })
    }

    fn local_snapshot<T>(
        &self,
        check: impl Fn(&Transaction<'_>) -> Result<T, HubStoreError>,
    ) -> Result<T, HubStoreError> {
        if matches!(
            self.open_mode,
            SqliteHubStoreOpenMode::ReadWrite
                | SqliteHubStoreOpenMode::ExistingCurrentWritable
                | SqliteHubStoreOpenMode::LocalWorker
                | SqliteHubStoreOpenMode::ExistingCurrentLiveReadOnly
        ) {
            return schema::RuntimeConnection::new(&self.database_path).snapshot(check);
        }
        // Preserve immutable read-only modes' prohibition on live WAL state.
        let mut connection = self.connect()?;
        let tx = connection.transaction().map_err(read_error)?;
        let value = check(&tx)?;
        tx.commit().map_err(read_error)?;
        Ok(value)
    }

    fn local_writer(&self) -> Result<Connection, HubStoreError> {
        if matches!(self.open_mode, SqliteHubStoreOpenMode::LocalWorker) {
            return self.connect();
        }
        if !matches!(
            self.open_mode,
            SqliteHubStoreOpenMode::ReadWrite | SqliteHubStoreOpenMode::ExistingCurrentWritable
        ) {
            return Err(unavailable("local control requires a writable Hub"));
        }
        // Initialization has already occurred. Never recreate a vanished Hub.
        schema::open_existing_current_writable_database(&self.database_path)
    }
}

fn verify_project(tx: &Transaction<'_>, project: &Project) -> Result<(), HubStoreError> {
    if !valid_id(&project.id) {
        return Err(HubStoreError::Conflict {
            entity: HubEntity::Project,
            message: "invalid local Project identifier".into(),
        });
    }
    check_project(tx, &project.id, project_path(&project.path)?)
}

fn verify_session(tx: &Transaction<'_>, project: &Project, id: &str) -> Result<(), HubStoreError> {
    verify_project(tx, project)?;
    verify_session_id(tx, &project.id, id)
}

fn verify_session_id(
    tx: &Transaction<'_>,
    project_id: &str,
    id: &str,
) -> Result<(), HubStoreError> {
    if !valid_id(id) {
        return Err(invalid_session("invalid local session identifier"));
    }
    check_session(tx, project_id, id, None)?;
    Ok(())
}

fn verify_run(
    tx: &Transaction<'_>,
    project_id: &str,
    conversation_id: &str,
    id: &str,
) -> Result<(), HubStoreError> {
    if !valid_id(id) {
        return Err(invalid_session("invalid local Run identifier"));
    }
    tx.query_row(
        "SELECT 1 FROM runs r JOIN prompts p ON p.id = r.prompt_id
         WHERE r.id = ?1 AND r.project_id = ?2 AND r.conversation_id = ?3
           AND p.conversation_id = r.conversation_id AND p.role = 'user'",
        params![id, project_id, conversation_id],
        |_| Ok(()),
    )
    .optional()
    .map_err(read_error)?
    .ok_or_else(|| not_found_conversation(conversation_id))
}

fn invalid_session(message: &str) -> HubStoreError {
    HubStoreError::Conflict {
        entity: HubEntity::Conversation,
        message: message.into(),
    }
}

fn valid_id(value: &str) -> bool {
    !value.is_empty()
        && value.len() <= MAX_HUB_ENTITY_ID_BYTES
        && !value.chars().any(|c| c.is_control() || c.is_whitespace())
}

fn valid_key(key: &str) -> bool {
    !key.trim().is_empty() && key.len() <= MAX_KEY_BYTES && !key.chars().any(char::is_control)
}

fn validate_request(project_id: &str, request: &BeginRunWithPrompt) -> Result<(), RunStoreError> {
    let run = &request.run;
    if run.project_id != project_id
        || !valid_id(&run.run_id)
        || !valid_id(&run.prompt_id)
        || run.run_id.starts_with("run-restart-")
        || run.run_id.starts_with("run-branch-")
        || !valid_key(&run.idempotency_key)
        || !valid_execution(&run.execution)
        || run.created_at_ms > i64::MAX as u64
    {
        return Err(RunStoreError::Conflict {
            entity: RunEntity::Run,
            message: "invalid local Run configuration".into(),
        });
    }
    if !valid_key(&request.prompt_idempotency_key)
        || request.prompt_content.len() > MAX_PROMPT_CONTENT_BYTES
        || request.prompt_content.contains('\0')
    {
        return Err(RunStoreError::Conflict {
            entity: RunEntity::Prompt,
            message: "invalid local Prompt or key".into(),
        });
    }
    Ok(())
}

fn valid_execution(execution: &RunExecution) -> bool {
    match &execution.provider {
        RunProvider::DeterministicRead { path } => {
            path.len() <= 4096
                && !path.trim().is_empty()
                && !path.contains(['\\', ':'])
                && !path.chars().any(char::is_control)
                && !path.split('/').any(|part| matches!(part, "" | "." | ".."))
                && execution.allowed_read_paths == std::slice::from_ref(path)
        }
        RunProvider::OpenAiAgent {
            dev: false,
            toolset_version: CURRENT_AGENT_TOOLSET_VERSION,
            workspace_identity: Some(_),
            model,
            endpoint,
        } => {
            !model.trim().is_empty()
                && !endpoint.trim().is_empty()
                && !model.chars().any(char::is_control)
                && !endpoint.chars().any(char::is_control)
                && execution.allowed_read_paths.is_empty()
        }
        _ => false,
    }
}

impl super::LocalRuntimeReader {
    /// Recognize the reserved ID namespace to route generic resume requests.
    /// This format alone never authorizes a control action.
    #[must_use]
    pub fn is_control_run_id(run: &str) -> bool {
        Self::control_suffix(run).is_some()
    }

    fn control_suffix(run: &str) -> Option<&str> {
        run.strip_prefix("rt1-").filter(|s| {
            s.len() == 64
                && s.bytes()
                    .all(|b| b.is_ascii_hexdigit() && !b.is_ascii_uppercase())
        })
    }

    /// Verify an existing local seed without acquiring a write transaction.
    /// Requires the original Run ID as well as the matching retry key.
    ///
    /// # Errors
    /// Rejects a missing, hidden, incompatible or incomplete seed.
    pub fn replay_local_run(
        &self,
        request: &BeginRunWithPrompt,
    ) -> Result<BeginRunResult, RunStoreError> {
        validate_request(self.project_id(), request)?;
        self.snapshot(|tx| {
            verify_session_id(tx, self.project_id(), &request.run.conversation_id)?;
            Ok(run_seed::replay_locked(tx, request))
        })
        .map_err(run_seed::from_hub)?
    }

    /// Get the journal head and, only after validating a completed journal,
    /// the final answer in the same authorized snapshot.
    ///
    /// # Errors
    /// Rejects inaccessible, unrelated, or corrupt local control Runs.
    pub fn control_result(
        &self,
        session: &str,
        run: &str,
    ) -> Result<(OwnedRunSummary, Option<String>), HubStoreError> {
        self.snapshot(|tx| {
            check_control(tx, self.project_id(), session, run)?;
            let summary = super::local_run_summary(tx, session, run, &mut 0)?
                .ok_or_else(|| super::corrupt("local control event exceeds its byte limit"))?;
            let answer = if summary.status == OwnedRunStatus::Completed {
                let inspection = inspect(tx, run)?;
                let RunRecoveryState::Terminal {
                    outcome: RunOutcome::Completed { answer },
                } = inspection.recovery.state
                else {
                    return Err(super::corrupt("inconsistent completed local Run"));
                };
                Some(answer)
            } else {
                None
            };
            Ok((summary, answer))
        })
    }

    /// Load and validate the full control journal for admission or recovery.
    ///
    /// # Errors
    /// Rejects inaccessible, unrelated, or corrupt local control Runs.
    pub fn inspect_control_run(
        &self,
        session: &str,
        run: &str,
    ) -> Result<RunInspection, HubStoreError> {
        self.snapshot(|tx| {
            check_control(tx, self.project_id(), session, run)?;
            inspect(tx, run)
        })
    }
}

fn inspect(tx: &Transaction<'_>, run: &str) -> Result<RunInspection, HubStoreError> {
    crate::sqlite_hub::run_read::inspect(tx, run).map_err(|e| match e {
        RunStoreError::Unavailable { .. } => unavailable("local control snapshot unavailable"),
        _ => super::corrupt("invalid local control journal"),
    })
}

fn check_control(
    tx: &Transaction<'_>,
    project: &str,
    session: &str,
    run: &str,
) -> Result<(), HubStoreError> {
    check_session(tx, project, session, None)?;
    verify_run(tx, project, session, run)?;
    if matches_control_keys(tx, run)? {
        return Ok(());
    }
    Err(not_found_conversation(session))
}

// The caller already checked the Project, ownerless session, Run and Prompt
// within this transaction. Only the two key comparisons remain.
pub(super) fn matches_control_keys(tx: &Transaction<'_>, run: &str) -> Result<bool, HubStoreError> {
    let Some(suffix) = super::LocalRuntimeReader::control_suffix(run) else {
        return Ok(false);
    };
    tx.query_row(
        "SELECT EXISTS(SELECT 1 FROM runs r INNER JOIN prompts p ON p.id = r.prompt_id
            WHERE r.id = ?1 AND r.idempotency_key = ?2 AND p.idempotency_key = ?3)",
        params![
            run,
            format!("runtime-run-{suffix}"),
            format!("runtime-prompt-{suffix}")
        ],
        |row| row.get(0),
    )
    .map_err(read_error)
}
