//! Pure recovery metadata for an uncertain pending Run-intent submission.
//!
//! This contract is deliberately separate from pending-write recovery v1,
//! whose frozen operation set covers only Prompt append and Conversation
//! creation. It excludes Prompt bytes and grants no execution authority.

use serde::Serialize;

pub const PENDING_RUN_INTENT_RECOVERY_SCHEMA_VERSION: &str = "forge.pending-run-intent-recovery/v1";
pub const PENDING_RUN_INTENT_RECOVERY_EVALUATION_MODE: &str = "pure_metadata_projection";
pub const PENDING_RUN_INTENT_RECOVERY_OPERATION: &str = "submit_pending_run_intent";
const MAX_IDENTIFIER_BYTES: usize = 128;
const MAX_IDEMPOTENCY_KEY_BYTES: usize = 256;

#[derive(Clone, Debug, Eq, PartialEq, Serialize)]
pub struct PendingRunIntentRecoveryMetadata {
    pub conversation_id: String,
    pub expected_version: u64,
    pub idempotency_key: String,
    pub state: String,
    pub attempted_at_ms: Option<u64>,
    pub last_observed_at_ms: Option<u64>,
}

#[derive(Clone, Debug, Eq, PartialEq)]
#[allow(
    clippy::struct_excessive_bools,
    reason = "The recovery projection exposes separately named retry and uncertainty flags."
)]
pub struct PendingRunIntentRecoveryProjection {
    pub schema_version: &'static str,
    pub evaluation_mode: &'static str,
    pub operation: &'static str,
    pub conversation_id: String,
    pub expected_version: u64,
    pub idempotency_key: String,
    pub state: String,
    pub pending: bool,
    pub unconfirmed: bool,
    pub retry_allowed: bool,
    pub same_key_required: bool,
    pub reconcile_before_retry: bool,
    pub attempted_at_ms: Option<u64>,
    pub last_observed_at_ms: Option<u64>,
}

#[derive(Clone, Debug, Eq, PartialEq)]
pub enum PendingRunIntentRecoveryError {
    InvalidConversationId,
    InvalidIdempotencyKey,
    InvalidState,
    ObservationTimeRegressed,
}

impl std::fmt::Display for PendingRunIntentRecoveryError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str(self.code())
    }
}

impl std::error::Error for PendingRunIntentRecoveryError {}

impl PendingRunIntentRecoveryError {
    #[must_use]
    pub const fn code(&self) -> &'static str {
        match self {
            Self::InvalidConversationId => "invalid_conversation_id",
            Self::InvalidIdempotencyKey => "invalid_idempotency_key",
            Self::InvalidState => "invalid_state",
            Self::ObservationTimeRegressed => "observation_time_regressed",
        }
    }
}

/// Projects caller-supplied pending Run-intent metadata into a same-key guard.
///
/// # Errors
///
/// Returns an error when the identifier, state, key, or observation times are
/// invalid. The projection never includes the submitted Prompt body.
pub fn project_pending_run_intent_recovery(
    metadata: PendingRunIntentRecoveryMetadata,
) -> Result<PendingRunIntentRecoveryProjection, PendingRunIntentRecoveryError> {
    validate_metadata(&metadata)?;
    let unconfirmed = metadata.state == "unconfirmed";
    Ok(PendingRunIntentRecoveryProjection {
        schema_version: PENDING_RUN_INTENT_RECOVERY_SCHEMA_VERSION,
        evaluation_mode: PENDING_RUN_INTENT_RECOVERY_EVALUATION_MODE,
        operation: PENDING_RUN_INTENT_RECOVERY_OPERATION,
        conversation_id: metadata.conversation_id,
        expected_version: metadata.expected_version,
        idempotency_key: metadata.idempotency_key,
        state: metadata.state,
        pending: true,
        unconfirmed,
        retry_allowed: true,
        same_key_required: true,
        reconcile_before_retry: unconfirmed,
        attempted_at_ms: metadata.attempted_at_ms,
        last_observed_at_ms: metadata.last_observed_at_ms,
    })
}

fn validate_metadata(
    metadata: &PendingRunIntentRecoveryMetadata,
) -> Result<(), PendingRunIntentRecoveryError> {
    if !valid_identifier(&metadata.conversation_id) {
        return Err(PendingRunIntentRecoveryError::InvalidConversationId);
    }
    if !valid_key(&metadata.idempotency_key) {
        return Err(PendingRunIntentRecoveryError::InvalidIdempotencyKey);
    }
    if !matches!(metadata.state.as_str(), "pending" | "unconfirmed") {
        return Err(PendingRunIntentRecoveryError::InvalidState);
    }
    if metadata
        .last_observed_at_ms
        .zip(metadata.attempted_at_ms)
        .is_some_and(|(observed, attempted)| observed < attempted)
    {
        return Err(PendingRunIntentRecoveryError::ObservationTimeRegressed);
    }
    Ok(())
}

fn valid_identifier(value: &str) -> bool {
    let bytes = value.as_bytes();
    !bytes.is_empty()
        && bytes.len() <= MAX_IDENTIFIER_BYTES
        && value.trim() == value
        && bytes[0].is_ascii_alphanumeric()
        && bytes.iter().skip(1).all(|byte| {
            byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'_' | b':' | b'+' | b'/' | b'-')
        })
}

fn valid_key(value: &str) -> bool {
    !value.trim().is_empty()
        && value.len() <= MAX_IDEMPOTENCY_KEY_BYTES
        && !value.chars().any(char::is_control)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn metadata() -> PendingRunIntentRecoveryMetadata {
        PendingRunIntentRecoveryMetadata {
            conversation_id: "conversation-1".into(),
            expected_version: 7,
            idempotency_key: "intent-key".into(),
            state: "unconfirmed".into(),
            attempted_at_ms: Some(10),
            last_observed_at_ms: Some(11),
        }
    }

    #[test]
    fn projection_is_versioned_body_free_and_same_key_only() {
        let projection = project_pending_run_intent_recovery(metadata()).unwrap();
        assert_eq!(
            projection.schema_version,
            PENDING_RUN_INTENT_RECOVERY_SCHEMA_VERSION
        );
        assert_eq!(projection.operation, PENDING_RUN_INTENT_RECOVERY_OPERATION);
        assert_eq!(projection.conversation_id, "conversation-1");
        assert_eq!(projection.expected_version, 7);
        assert!(projection.pending);
        assert!(projection.unconfirmed);
        assert!(projection.retry_allowed);
        assert!(projection.same_key_required);
        assert!(projection.reconcile_before_retry);
    }

    #[test]
    fn projection_rejects_invalid_identifier_key_state_and_time() {
        let cases = [
            ("identifier", {
                let mut value = metadata();
                value.conversation_id = " invalid".into();
                value
            }),
            ("key", {
                let mut value = metadata();
                value.idempotency_key = "bad\nkey".into();
                value
            }),
            ("state", {
                let mut value = metadata();
                value.state = "complete".into();
                value
            }),
            ("time", {
                let mut value = metadata();
                value.last_observed_at_ms = Some(9);
                value
            }),
        ];
        for (name, value) in cases {
            assert!(
                project_pending_run_intent_recovery(value).is_err(),
                "{name}"
            );
        }
    }
}
