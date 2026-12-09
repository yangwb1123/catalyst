use super::{
    ArtifactRef, AttemptRef, EXECUTION_ATTEMPT_V1, EXECUTION_ATTEMPT_V2, EffectClassification,
    EnvironmentDigest, ExecutionAttempt, ExecutionAttemptV2, ExecutionEffect, ExecutionEvidence,
    ExecutionTarget, ExecutionTargetRef, ExecutionTargetScope, ExecutionTargetStatus,
    LOCAL_WORKSPACE_READ_ADAPTER_ID, LegacyEnvironmentDigest, Mobility, PlacementConstraint,
    ToolInvocationRef, WORKSPACE_READ_ENVIRONMENT_REASON,
};
use crate::Capability;

fn invocation(sequence: u64) -> ToolInvocationRef {
    ToolInvocationRef {
        session_id: "session-1".into(),
        run_id: "run-1".into(),
        tool_call_id: "call-1".into(),
        tool_started_sequence: sequence,
    }
}

#[test]
fn local_target_attempt_and_legacy_evidence_match_frozen_fixture() {
    let target = ExecutionTarget::local();
    let attempt = ExecutionAttempt::local_process(invocation(4));
    let evidence = ExecutionEvidence::legacy_local_process_v1(
        attempt.attempt_ref.clone(),
        attempt.target_ref.clone(),
        Some(0),
        30,
        false,
    );
    let artifact_ref = ArtifactRef {
        artifact_id: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
            .into(),
        sha256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef".into(),
        media_type: "application/octet-stream".into(),
        size_bytes: 16,
    };
    let fixture: serde_json::Value = serde_json::from_str(include_str!(
        "../../../tests/fixtures/local_execution_attempt.v1.json"
    ))
    .expect("fixture parses");

    let actual = serde_json::json!({
        "target": target,
        "attempt": attempt,
        "evidence": evidence,
        "artifact_ref": artifact_ref,
    });
    assert_eq!(actual, fixture);
}

#[test]
fn process_attempt_is_pinned_local_without_artifact_claims() {
    let attempt = ExecutionAttempt::local_process(invocation(8));

    assert_eq!(attempt.v, EXECUTION_ATTEMPT_V1);
    assert_eq!(attempt.target_ref.target_id, "local");
    assert_eq!(
        attempt.placement_constraint,
        PlacementConstraint {
            target_required: ExecutionTargetRef {
                target_id: "local".into(),
                kind: super::ExecutionTargetKind::Local,
                scope: ExecutionTargetScope::CurrentRuntimeOnly,
            },
        }
    );
    assert!(matches!(
        attempt.environment_digest,
        LegacyEnvironmentDigest::NotCaptured { .. }
    ));
    assert!(attempt.input_artifacts.is_empty());
    assert!(attempt.output_artifacts.is_empty());
    assert_eq!(
        attempt.effect,
        ExecutionEffect {
            capability: Capability::Process,
            classification: EffectClassification::PotentiallySideEffecting,
        }
    );
    assert_eq!(attempt.mobility, Mobility::Pinned);
}

#[test]
fn workspace_read_attempt_is_v2_read_only_and_content_free() {
    let attempt = ExecutionAttemptV2::local_workspace_read(invocation(9));

    assert_eq!(attempt.v, EXECUTION_ATTEMPT_V2);
    assert_eq!(attempt.effect.capability, Capability::WorkspaceRead);
    assert_eq!(
        attempt.effect.classification,
        EffectClassification::ReadOnly
    );
    assert_eq!(attempt.mobility, Mobility::Pinned);
    assert!(attempt.input_artifacts.is_empty());
    assert!(attempt.output_artifacts.is_empty());
    assert_eq!(
        attempt.environment_digest,
        EnvironmentDigest::NotCaptured {
            reason: WORKSPACE_READ_ENVIRONMENT_REASON,
        }
    );
    let encoded = serde_json::to_string(&attempt).expect("attempt serializes");
    assert!(!encoded.contains("path"));
    assert!(!encoded.contains("content"));
    assert!(!encoded.contains("arguments"));
}

#[test]
fn local_targets_have_distinct_adapters_but_the_same_runtime_ref() {
    let process = ExecutionTarget::local();
    let workspace_read = ExecutionTarget::local_workspace_read();

    assert_eq!(process.status, ExecutionTargetStatus::Ready);
    assert_eq!(process.target_ref, workspace_read.target_ref);
    assert_eq!(workspace_read.adapter_id, LOCAL_WORKSPACE_READ_ADAPTER_ID);
    assert_eq!(
        process.target_ref.scope,
        ExecutionTargetScope::CurrentRuntimeOnly
    );
    let value = serde_json::to_value(workspace_read).expect("target serializes");
    assert!(value.get("transport").is_none());
    assert!(value.get("identity_ref").is_none());
    assert!(value.get("capability_snapshot_ref").is_none());
}

#[test]
fn attempt_reference_uses_existing_started_event_sequence() {
    let invocation = invocation(19);
    let attempt = ExecutionAttempt::local_process(invocation.clone());
    assert_eq!(
        attempt.attempt_ref,
        AttemptRef {
            session_id: "session-1".into(),
            run_id: "run-1".into(),
            tool_started_sequence: 19,
        }
    );
    assert_eq!(attempt.tool_invocation, invocation);
}

#[test]
fn local_process_attempt_can_bind_a_non_secret_environment_digest() {
    let attempt = ExecutionAttempt::local_process_with_environment(
        invocation(19),
        LegacyEnvironmentDigest::Captured {
            algorithm: super::ENVIRONMENT_DIGEST_ALGORITHM.into(),
            sha256: "a".repeat(64),
            entry_count: 2,
        },
    );
    assert!(matches!(
        attempt.environment_digest,
        LegacyEnvironmentDigest::Captured { entry_count: 2, .. }
    ));
    assert!(attempt.input_artifacts.is_empty());
    assert!(attempt.output_artifacts.is_empty());
    assert_eq!(attempt.mobility, Mobility::Pinned);
}
