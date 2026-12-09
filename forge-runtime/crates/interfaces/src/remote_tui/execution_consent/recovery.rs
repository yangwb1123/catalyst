use std::io::Write;

use serde_json::{Value, json};

use super::super::super::{execution_consent_mutation, validation};
use super::super::RemoteError;
use super::super::state::{PendingExecutionConsent, TuiState, io_error};

const SCHEMA_VERSION: &str = "forge.remote-execution-consent-recovery/v1";
const EVALUATION_MODE: &str = "operator_replay_only";

pub(in crate::remote_command::tui) fn write_pending_recovery<W: Write>(
    state: &TuiState,
    writer: &mut W,
) -> Result<bool, RemoteError> {
    let Some(pending) = state.pending_execution_consent.as_ref() else {
        return Ok(false);
    };
    let recovery = recovery_value(pending)?;
    writeln!(writer, "Pending execution-consent recovery: {recovery}").map_err(io_error)?;
    Ok(true)
}

fn recovery_value(pending: &PendingExecutionConsent) -> Result<Value, RemoteError> {
    match pending {
        PendingExecutionConsent::Grant(pending) => {
            validation::validate_conversation_id(&pending.conversation_id)?;
            execution_consent_mutation::build_grant_request(
                &pending.project_id,
                &pending.profile_id,
                &pending.profile_sha256,
                pending.expires_at_ms,
            )?;
            validate_key(&pending.idempotency_key)?;
            Ok(json!({
                "schema_version": SCHEMA_VERSION,
                "evaluation_mode": EVALUATION_MODE,
                "operation": "grant_execution_consent",
                "state": "unconfirmed",
                "conversation_id": pending.conversation_id,
                "expected_project_id": pending.project_id,
                "expected_profile_id": pending.profile_id,
                "expected_profile_sha256": pending.profile_sha256,
                "expires_at_ms": pending.expires_at_ms,
                "idempotency_key": pending.idempotency_key,
                "client_instance_id": pending.client_instance_id,
            }))
        }
        PendingExecutionConsent::Revoke(pending) => {
            validation::validate_entity_id(&pending.grant_id, "execution consent grant")?;
            validate_key(&pending.idempotency_key)?;
            Ok(json!({
                "schema_version": SCHEMA_VERSION,
                "evaluation_mode": EVALUATION_MODE,
                "operation": "revoke_execution_consent",
                "state": "unconfirmed",
                "grant_id": pending.grant_id,
                "idempotency_key": pending.idempotency_key,
            }))
        }
    }
}

fn validate_key(key: &str) -> Result<(), RemoteError> {
    if key.is_empty() || key.len() > 128 || key.chars().any(char::is_control) {
        return Err(RemoteError(
            "pending execution-consent recovery key is invalid".into(),
        ));
    }
    Ok(())
}
