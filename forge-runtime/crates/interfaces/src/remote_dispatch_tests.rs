use std::io::Cursor;

use super::{
    consent_acknowledgement, pending_write_recovery, prompt_acknowledgement, read_prompt_from_stdin,
};
use crate::args::{MAX_PROMPT_BYTES, RemoteCommand};
use serde_json::json;

#[test]
fn prompt_acknowledgement_exposes_replay_status() {
    assert_eq!(
        prompt_acknowledgement(&json!({"replayed": false})),
        "Prompt stored. No Run was started."
    );
    assert_eq!(
        prompt_acknowledgement(&json!({"replayed": true})),
        "Prompt retry replayed the existing message. No Run was started."
    );
    assert_eq!(
        prompt_acknowledgement(&json!({})),
        "Prompt receipt did not identify replay status. No Run was started."
    );
}

#[test]
fn consent_acknowledgement_distinguishes_historical_replay() {
    let grant = RemoteCommand::ExecutionConsentGrant {
        conversation_id: "conversation-1".into(),
        expected_project_id: "project-1".into(),
        expected_profile_id: "profile-1".into(),
        expected_profile_sha256: "a".repeat(64),
        expires_at_ms: 2,
        instance_id: None,
        instance_view: None,
    };
    let fresh = consent_acknowledgement(&grant, &json!({"replayed": false})).unwrap();
    let replay = consent_acknowledgement(&grant, &json!({"replayed": true})).unwrap();
    assert!(fresh.contains("grant recorded"));
    assert!(fresh.contains("No Run was created or started"));
    assert!(replay.contains("does not assert the consent is currently active"));
}

#[test]
fn stdin_prompt_preserves_multiline_utf8_content() {
    let mut input = Cursor::new("第一行\nsecond line\n");

    assert_eq!(
        read_prompt_from_stdin(&mut input).unwrap(),
        "第一行\nsecond line\n"
    );
}

#[test]
fn stdin_prompt_accepts_exact_limit_and_rejects_overflow() {
    let mut exact = Cursor::new(vec![b'x'; MAX_PROMPT_BYTES]);
    assert_eq!(
        read_prompt_from_stdin(&mut exact).unwrap().len(),
        MAX_PROMPT_BYTES
    );

    let mut oversized = Cursor::new(vec![b'x'; MAX_PROMPT_BYTES + 1]);
    let error = read_prompt_from_stdin(&mut oversized).unwrap_err();
    assert!(error.to_string().contains("at most 262144 bytes"));
}

#[test]
fn stdin_prompt_rejects_empty_and_invalid_utf8_content() {
    let mut empty = Cursor::new(" \n\t");
    assert_eq!(
        read_prompt_from_stdin(&mut empty).unwrap_err().to_string(),
        "remote prompt must not be empty"
    );

    let mut invalid = Cursor::new(vec![0xff]);
    assert_eq!(
        read_prompt_from_stdin(&mut invalid)
            .unwrap_err()
            .to_string(),
        "remote stdin prompt must be valid UTF-8"
    );
}

#[test]
fn prompt_receipt_recovery_uses_the_frozen_append_prompt_operation() {
    let command = RemoteCommand::PromptsReceipt {
        conversation_id: "conversation-1".into(),
        expected_version: 7,
        content: "private prompt".into(),
        instance_id: None,
        instance_view: None,
    };
    let encoded = pending_write_recovery(&command, Some("prompt-key")).unwrap();
    let value: serde_json::Value = serde_json::from_str(&encoded).unwrap();
    assert_eq!(value["schema_version"], "forge.pending-write-recovery/v1");
    assert_eq!(value["operation"], "append_prompt");
    assert_eq!(value["conversation_id"], "conversation-1");
    assert_eq!(value["expected_version"], 7);
    assert!(value.get("content").is_none());
}

#[test]
fn pending_run_intent_recovery_uses_its_dedicated_contract() {
    let command = RemoteCommand::PendingRunIntentSubmit {
        conversation_id: "conversation-1".into(),
        expected_version: 9,
        content: "private intent prompt".into(),
        instance_id: None,
        instance_view: None,
    };
    let encoded = pending_write_recovery(&command, Some("intent-key")).unwrap();
    let value: serde_json::Value = serde_json::from_str(&encoded).unwrap();
    assert_eq!(
        value["schema_version"],
        "forge.pending-run-intent-recovery/v1"
    );
    assert_eq!(value["operation"], "submit_pending_run_intent");
    assert_eq!(value["conversation_id"], "conversation-1");
    assert_eq!(value["expected_version"], 9);
    assert_eq!(value["idempotency_key"], "intent-key");
    assert!(value.get("content").is_none());
}
