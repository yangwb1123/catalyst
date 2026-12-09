//! Explicit local preparation of an admitted intent; no provider or tool effects.

use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

use crate::{BeginRunResult, ConversationOwner, RunEntity, RunExecution, RunStoreError};

mod queue;
mod validation;
pub use queue::{
    LocalIntentCancellation, LocalIntentCancellationDisposition, LocalIntentDiagnosis,
    LocalIntentExplanation, LocalIntentPage, LocalIntentPageRequest, LocalIntentPreparation,
    LocalIntentSelection, LocalIntentSummary, MAX_LOCAL_INTENT_PAGE_LIMIT,
};

pub const LOCAL_INTENT_RUN_PROFILE_VERSION: u16 = 1;
pub const MAX_LOCAL_INTENT_RUN_PROFILE_BYTES: usize = 64 * 1024;

/// Operator-supplied execution bytes pinned by a Project consent declaration.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalIntentRunProfile {
    pub v: u16,
    pub profile_id: String,
    pub execution: RunExecution,
}

impl LocalIntentRunProfile {
    /// Parses exact compact serde JSON, optionally followed by one LF.
    ///
    /// # Errors
    /// Rejects oversized, noncanonical, unknown, duplicate, or invalid values.
    pub fn from_bytes(bytes: &[u8]) -> Result<Self, RunStoreError> {
        let canonical = bytes.strip_suffix(b"\n").unwrap_or(bytes);
        if canonical.is_empty() || canonical.len() > MAX_LOCAL_INTENT_RUN_PROFILE_BYTES {
            return Err(invalid("local intent profile exceeds its byte bounds"));
        }
        let value: Self = serde_json::from_slice(canonical)
            .map_err(|_| invalid("local intent profile JSON is invalid"))?;
        if value.to_bytes()? != canonical {
            return Err(invalid("local intent profile JSON is not canonical"));
        }
        Ok(value)
    }

    /// Encodes the exact bytes hashed by the consent profile pin.
    ///
    /// # Errors
    /// Rejects invalid or oversized profiles before returning bytes.
    pub fn to_bytes(&self) -> Result<Vec<u8>, RunStoreError> {
        self.validate()?;
        self.encode()
    }

    /// Hashes canonical profile bytes without a trailing LF.
    ///
    /// # Errors
    /// Rejects any profile that cannot be validated and canonically encoded.
    pub fn digest(&self) -> Result<[u8; 32], RunStoreError> {
        Ok(Sha256::digest(self.to_bytes()?).into())
    }

    /// Validates a bounded local execution declaration, without observing a host.
    ///
    /// # Errors
    /// Rejects invalid profile identity, provider, limits, or read-path policy.
    pub fn validate(&self) -> Result<(), RunStoreError> {
        if self.v != LOCAL_INTENT_RUN_PROFILE_VERSION || !validation::identifier(&self.profile_id) {
            return Err(invalid(
                "local intent profile identity or version is invalid",
            ));
        }
        validation::execution(&self.execution)?;
        self.encode().map(|_| ())
    }

    fn encode(&self) -> Result<Vec<u8>, RunStoreError> {
        let bytes = serde_json::to_vec(self)
            .map_err(|_| invalid("local intent profile cannot be encoded"))?;
        if bytes.len() > MAX_LOCAL_INTENT_RUN_PROFILE_BYTES {
            return Err(invalid("local intent profile exceeds its byte bounds"));
        }
        Ok(bytes)
    }
}

/// Trusted local operator inputs, never an HTTP caller's execution declaration.
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct PrepareIntentRun {
    pub owner: ConversationOwner,
    pub intent_id: String,
    pub project_id: String,
    pub profile: LocalIntentRunProfile,
}

#[derive(Clone, Debug, Eq, PartialEq)]
pub struct PreparedIntentRun {
    pub intent_id: String,
    pub result: BeginRunResult,
}

/// A cooperative check immediately before starting a model or tool invocation.
/// A successful check does not authorize or interrupt an already released effect.
pub trait RunExecutionCheck: Send + Sync {
    /// Revalidates the current execution boundary without dispatching an effect.
    ///
    /// # Errors
    /// Any denial or unavailable state must prevent the next invocation.
    fn check(&self) -> Result<(), RunStoreError>;
}

pub trait IntentRunStore: Send + Sync {
    /// Rechecks one exact bound intent and its original live consent in a snapshot.
    /// Callers hold the Run execution guard across execution, not this transaction.
    ///
    /// # Errors
    /// Rejects mismatched, cancelled, expired, revoked, corrupt or missing state.
    fn check_intent_run_execution(
        &self,
        request: &PrepareIntentRun,
        run_id: &str,
    ) -> Result<(), RunStoreError>;

    /// Atomically binds an admitted intent to one Run and its durable seed.
    /// Existing bindings replay without another Run, provider, or tool effect.
    ///
    /// # Errors
    /// Rejects ownership, profile, consent, binding, and persistence failures.
    fn prepare_intent_run(
        &self,
        request: &PrepareIntentRun,
    ) -> Result<PreparedIntentRun, RunStoreError>;

    /// Lists bounded, owner- and Project-scoped local observations in one snapshot.
    ///
    /// # Errors
    /// Rejects invalid pagination, inconsistent records, or unavailable storage.
    fn list_local_intents(
        &self,
        request: &LocalIntentPageRequest,
    ) -> Result<LocalIntentPage, RunStoreError>;

    /// Observes one exact local intent without returning its content.
    ///
    /// # Errors
    /// Rejects missing or foreign intents, inconsistent records, or unavailable storage.
    fn observe_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentSummary, RunStoreError>;

    /// Diagnoses one source-bound Run using a complete journal in the same snapshot.
    ///
    /// # Errors
    /// Rejects foreign or missing selections, inconsistent history, and read limits.
    fn explain_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentExplanation, RunStoreError>;

    /// Cancels before execution, under the same local execution guard as resume.
    ///
    /// # Errors
    /// Rejects busy execution, started Runs, identity mismatches, or corrupt receipts.
    fn cancel_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentCancellation, RunStoreError>;
}

fn invalid(message: &str) -> RunStoreError {
    RunStoreError::Conflict {
        entity: RunEntity::Run,
        message: message.into(),
    }
}
