#![allow(clippy::unwrap_used)]

use std::time::{SystemTime, UNIX_EPOCH};

use serde_json::{Value, json};

use super::super::super::{OwnedConversationEntry, RemoteClient, state::TuiState};

pub(super) const DIGEST: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

pub(super) fn selected_state() -> TuiState {
    TuiState {
        selected_id: Some("c-1".into()),
        selected_entry: Some(OwnedConversationEntry {
            conversation: super::super::fixtures::conversation_projection("c-1", "Shared"),
            aggregate_version: 2,
        }),
        ..TuiState::default()
    }
}

pub(super) fn preview_response() -> Value {
    json!({
        "conversation_id": "c-1",
        "project_id": "project-1",
        "profile_id": "profile-reviewed-v1",
        "profile_sha256": DIGEST,
        "maximum_ttl_ms": 3_600_000_u64
    })
}

pub(super) fn expiry() -> u64 {
    u64::try_from(
        SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .unwrap()
            .as_millis(),
    )
    .unwrap()
        + 60_000
}

pub(super) fn grant_response(expires_at_ms: u64, replayed: bool) -> Value {
    json!({
        "grant": {
            "grant_id": "grant-1",
            "project_id": "project-1",
            "profile_id": "profile-reviewed-v1",
            "profile_sha256": DIGEST,
            "granted_at_ms": expires_at_ms - 1_000,
            "expires_at_ms": expires_at_ms
        },
        "replayed": replayed
    })
}

pub(super) fn revoke_response(replayed: bool) -> Value {
    json!({
        "revocation": {
            "event_id": "event-1",
            "grant_id": "grant-1",
            "revoked_at_ms": 2_000
        },
        "replayed": replayed
    })
}

pub(super) async fn dispatch(
    client: &RemoteClient,
    state: &mut TuiState,
    command: &str,
    writer: &mut Vec<u8>,
) {
    let exited =
        super::super::super::commands::dispatch_command(client, state, None, command, writer)
            .await
            .unwrap();
    assert!(!exited);
}
