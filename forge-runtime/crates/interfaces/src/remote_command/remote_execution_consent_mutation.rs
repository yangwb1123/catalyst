use reqwest::StatusCode;
use serde::{Deserialize, Serialize};
use serde_json::Value;

use super::RemoteError;

const MAX_SAFE_JSON_INTEGER: u64 = 9_007_199_254_740_991;

#[derive(Debug, Serialize)]
pub(super) struct GrantExecutionConsentRequest {
    confirm_execution_profile: bool,
    expected_project_id: String,
    expected_profile_id: String,
    expected_profile_sha256: String,
    expires_at_ms: u64,
}

#[derive(Clone, Debug, Eq, PartialEq)]
pub(super) struct ValidatedGrantExecutionConsent {
    pub(super) grant_id: String,
    pub(super) replayed: bool,
}

#[derive(Clone, Debug, Eq, PartialEq)]
pub(super) struct ValidatedRevokeExecutionConsent {
    pub(super) event_id: String,
    pub(super) grant_id: String,
    pub(super) replayed: bool,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct GrantResponse {
    grant: GrantReceipt,
    replayed: bool,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct GrantReceipt {
    grant_id: String,
    project_id: String,
    profile_id: String,
    profile_sha256: String,
    granted_at_ms: u64,
    expires_at_ms: u64,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct RevokeResponse {
    revocation: RevokeReceipt,
    replayed: bool,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct RevokeReceipt {
    event_id: String,
    grant_id: String,
    revoked_at_ms: u64,
}

pub(super) fn build_grant_request(
    project_id: &str,
    profile_id: &str,
    profile_sha256: &str,
    expires_at_ms: u64,
) -> Result<GrantExecutionConsentRequest, RemoteError> {
    validate_id(project_id, "Project")?;
    validate_id(profile_id, "execution profile")?;
    if !valid_digest(profile_sha256) || !valid_time(expires_at_ms) {
        return Err(RemoteError(
            "execution-consent grant confirmation is invalid".into(),
        ));
    }
    Ok(GrantExecutionConsentRequest {
        confirm_execution_profile: true,
        expected_project_id: project_id.into(),
        expected_profile_id: profile_id.into(),
        expected_profile_sha256: profile_sha256.into(),
        expires_at_ms,
    })
}

pub(super) fn validate_grant_response(
    status: StatusCode,
    value: &Value,
    request: &GrantExecutionConsentRequest,
) -> Result<ValidatedGrantExecutionConsent, RemoteError> {
    let response: GrantResponse =
        serde_json::from_value(value.clone()).map_err(|_| invalid_grant_receipt())?;
    validate_grant_status(status, response.replayed)?;
    validate_grant_receipt(&response.grant, request)?;
    Ok(ValidatedGrantExecutionConsent {
        grant_id: response.grant.grant_id,
        replayed: response.replayed,
    })
}

pub(super) fn validate_revoke_response(
    status: StatusCode,
    value: &Value,
    expected_grant_id: &str,
) -> Result<ValidatedRevokeExecutionConsent, RemoteError> {
    validate_id(expected_grant_id, "consent grant")?;
    let response: RevokeResponse =
        serde_json::from_value(value.clone()).map_err(|_| invalid_revoke_receipt())?;
    if status != StatusCode::OK {
        return Err(invalid_revoke_receipt());
    }
    let RevokeResponse {
        revocation: receipt,
        replayed,
    } = response;
    if receipt.grant_id != expected_grant_id
        || validate_id(&receipt.event_id, "consent revocation event").is_err()
        || !valid_time(receipt.revoked_at_ms)
    {
        return Err(invalid_revoke_receipt());
    }
    Ok(ValidatedRevokeExecutionConsent {
        event_id: receipt.event_id,
        grant_id: receipt.grant_id,
        replayed,
    })
}

fn validate_grant_status(status: StatusCode, replayed: bool) -> Result<(), RemoteError> {
    let expected = if replayed {
        StatusCode::OK
    } else {
        StatusCode::CREATED
    };
    if status == expected {
        Ok(())
    } else {
        Err(invalid_grant_receipt())
    }
}

fn validate_grant_receipt(
    receipt: &GrantReceipt,
    request: &GrantExecutionConsentRequest,
) -> Result<(), RemoteError> {
    let bound = receipt.project_id == request.expected_project_id
        && receipt.profile_id == request.expected_profile_id
        && receipt.profile_sha256 == request.expected_profile_sha256
        && receipt.expires_at_ms == request.expires_at_ms;
    let valid = validate_id(&receipt.grant_id, "consent grant").is_ok()
        && validate_id(&receipt.project_id, "Project").is_ok()
        && validate_id(&receipt.profile_id, "execution profile").is_ok()
        && valid_digest(&receipt.profile_sha256)
        && valid_time(receipt.granted_at_ms)
        && receipt.granted_at_ms < receipt.expires_at_ms;
    if bound && valid {
        Ok(())
    } else {
        Err(invalid_grant_receipt())
    }
}

fn validate_id(value: &str, label: &str) -> Result<(), RemoteError> {
    if value.trim().is_empty()
        || value.len() > 128
        || value.contains('/')
        || value.chars().any(char::is_control)
    {
        return Err(RemoteError(format!("{label} id is invalid")));
    }
    Ok(())
}

fn valid_digest(value: &str) -> bool {
    value.len() == 64
        && value
            .bytes()
            .all(|byte| byte.is_ascii_digit() || matches!(byte, b'a'..=b'f'))
}

fn valid_time(value: u64) -> bool {
    value > 0 && value <= MAX_SAFE_JSON_INTEGER
}

fn invalid_grant_receipt() -> RemoteError {
    RemoteError("Forge API returned an invalid execution-consent grant receipt".into())
}

fn invalid_revoke_receipt() -> RemoteError {
    RemoteError("Forge API returned an invalid execution-consent revoke receipt".into())
}

#[cfg(test)]
#[path = "remote_execution_consent_mutation_tests.rs"]
mod tests;
