use std::sync::Arc;

mod execution_check;
pub use execution_check::IntentRunExecutionCheck;

use crate::runtime_domain::{
    ConversationOwner, IntentRunStore, LocalIntentCancellation, LocalIntentExplanation,
    LocalIntentPage, LocalIntentPageRequest, LocalIntentSelection, LocalIntentSummary,
    MAX_CONVERSATION_OWNER_ISSUER_BYTES, MAX_CONVERSATION_OWNER_SUBJECT_BYTES,
    MAX_CONVERSATION_OWNER_TENANT_BYTES, MAX_HUB_ENTITY_ID_BYTES, MAX_LOCAL_INTENT_PAGE_LIMIT,
    PrepareIntentRun, PreparedIntentRun, RunEntity, RunStoreError,
};

/// Local intent management; this service never invokes a provider or tool.
pub struct IntentRunService {
    store: Arc<dyn IntentRunStore>,
}

impl IntentRunService {
    #[must_use]
    pub fn new(store: Arc<dyn IntentRunStore>) -> Self {
        Self { store }
    }

    /// Validates trusted local inputs before atomically preparing one Run.
    ///
    /// # Errors
    /// Returns input failures before calling storage, or its exact store error.
    pub fn prepare(&self, request: &PrepareIntentRun) -> Result<PreparedIntentRun, RunStoreError> {
        validate_owner(&request.owner)?;
        for value in [&request.intent_id, &request.project_id] {
            validate_identifier(value)?;
        }
        request.profile.validate()?;
        self.store.prepare_intent_run(request)
    }

    /// Constructs a local execution check without reading storage or authorizing an effect.
    ///
    /// # Errors
    /// Rejects invalid local identities, Run identifiers, or execution profiles.
    pub fn execution_check(
        &self,
        request: PrepareIntentRun,
        run_id: String,
    ) -> Result<Arc<IntentRunExecutionCheck>, RunStoreError> {
        validate_owner(&request.owner)?;
        for value in [&request.intent_id, &request.project_id, &run_id] {
            validate_identifier(value)?;
        }
        request.profile.validate()?;
        Ok(Arc::new(IntentRunExecutionCheck::new(
            self.store.clone(),
            request,
            run_id,
        )))
    }

    /// Returns a bounded snapshot of this owner's Project queue.
    ///
    /// # Errors
    /// Invalid identities or cursors fail before storage is called.
    pub fn list(&self, request: &LocalIntentPageRequest) -> Result<LocalIntentPage, RunStoreError> {
        validate_owner(&request.owner)?;
        validate_identifier(&request.project_id)?;
        if !(1..=MAX_LOCAL_INTENT_PAGE_LIMIT).contains(&request.limit) {
            return Err(invalid_identity());
        }
        if let Some(cursor) = &request.before {
            validate_identifier(&cursor.intent_id)?;
            if i64::try_from(cursor.submitted_at_ms).is_err() {
                return Err(invalid_identity());
            }
        }
        self.store.list_local_intents(request)
    }

    /// Observes metadata for one exact owner and Project selection.
    ///
    /// # Errors
    /// Returns validation or storage errors without reading content externally.
    pub fn observe(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentSummary, RunStoreError> {
        validate_selection(request)?;
        self.store.observe_local_intent(request)
    }

    /// Diagnoses historical intent and Run state without authorizing execution.
    ///
    /// # Errors
    /// Returns validation or storage failures without retrying or executing work.
    pub fn explain(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentExplanation, RunStoreError> {
        validate_selection(request)?;
        self.store.explain_local_intent(request)
    }

    /// Cancels an unprepared intent or a Run with only its initial seed.
    ///
    /// # Errors
    /// Returns a conflict for active/started execution or any storage failure.
    pub fn cancel(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentCancellation, RunStoreError> {
        validate_selection(request)?;
        self.store.cancel_local_intent(request)
    }
}

fn validate_selection(request: &LocalIntentSelection) -> Result<(), RunStoreError> {
    validate_owner(&request.owner)?;
    validate_identifier(&request.project_id)?;
    validate_identifier(&request.intent_id)
}

fn validate_owner(owner: &ConversationOwner) -> Result<(), RunStoreError> {
    for (value, maximum) in [
        (&owner.issuer, MAX_CONVERSATION_OWNER_ISSUER_BYTES),
        (&owner.subject, MAX_CONVERSATION_OWNER_SUBJECT_BYTES),
        (&owner.tenant_id, MAX_CONVERSATION_OWNER_TENANT_BYTES),
    ] {
        validate_owner_text(value, maximum)?;
    }
    Ok(())
}

fn validate_owner_text(value: &str, maximum: usize) -> Result<(), RunStoreError> {
    if value.trim().is_empty() || value.len() > maximum || value.chars().any(char::is_control) {
        return Err(invalid_identity());
    }
    Ok(())
}

fn validate_identifier(value: &str) -> Result<(), RunStoreError> {
    if value.trim() != value {
        return Err(invalid_identity());
    }
    validate_owner_text(value, MAX_HUB_ENTITY_ID_BYTES)
}

fn invalid_identity() -> RunStoreError {
    RunStoreError::Conflict {
        entity: RunEntity::Run,
        message: "local intent preparation identity is invalid".into(),
    }
}
