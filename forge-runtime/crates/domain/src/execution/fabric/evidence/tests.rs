use serde::{Deserialize, Serialize};
use serde_json::json;

use super::{
    ExecutionEvidence, LocalEvidenceValidation, LocalProcessEvidenceV1, LocalProcessEvidenceV2,
    LocalProcessObservationV2, LocalWorkspaceReadEvidenceV2, RenderedOutputDigest,
    WorkspaceReadToolName,
};
use crate::Capability;
use crate::execution::fabric::{
    AttemptRef, EXECUTION_EVIDENCE_V1, EffectClassification, EnvironmentDigest,
    EnvironmentNotCapturedReason, ExecutionAttemptV2, ExecutionTarget, LocalProcessEvidenceSource,
    ToolInvocationRef,
};

fn invocation(sequence: u64) -> ToolInvocationRef {
    ToolInvocationRef {
        session_id: "session-1".into(),
        run_id: "run-1".into(),
        tool_call_id: "call-1".into(),
        tool_started_sequence: sequence,
    }
}

fn context<'a>(
    call_id: &'a str,
    tool_name: &'a str,
    output: &'a str,
) -> LocalEvidenceValidation<'a> {
    LocalEvidenceValidation {
        session_id: "session-1",
        run_id: "run-1",
        call_id,
        tool_name,
        finished_sequence: 5,
        output,
        is_error: false,
        truncated: false,
    }
}

fn legacy_evidence() -> ExecutionEvidence {
    ExecutionEvidence::legacy_local_process_v1(
        AttemptRef {
            session_id: "session-1".into(),
            run_id: "run-1".into(),
            tool_started_sequence: 4,
        },
        ExecutionTarget::local().target_ref,
        Some(0),
        2,
        false,
    )
}

#[test]
fn legacy_process_v1_preserves_its_exact_field_order_and_shape() {
    let encoded = serde_json::to_string(&ExecutionEvidence::legacy_local_process_v1(
        AttemptRef {
            session_id: "session-1".into(),
            run_id: "run-1".into(),
            tool_started_sequence: 4,
        },
        ExecutionTarget::local().target_ref,
        Some(0),
        30,
        false,
    ))
    .expect("legacy evidence serializes");

    assert_eq!(
        encoded,
        concat!(
            r#"{"v":1,"attempt_ref":{"session_id":"session-1","run_id":"run-1","tool_started_sequence":4},"#,
            r#""target_ref":{"target_id":"local","kind":"local","scope":"current_runtime_only"},"#,
            r#""source":"local_process_observation","observation":{"exit_code":0,"#,
            r#""rendered_output_bytes":30,"output_truncated":false}}"#,
        )
    );
    let decoded: ExecutionEvidence = serde_json::from_str(&encoded).expect("v1 remains readable");
    assert_eq!(serde_json::to_string(&decoded).unwrap(), encoded);
}

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct EvidenceV2Fixture {
    process: ExecutionEvidence,
    workspace_read: ExecutionEvidence,
    workspace_edit: ExecutionEvidence,
}

#[test]
fn v2_fixture_round_trips_all_complete_content_free_branches() {
    const RAW: &str = include_str!("../../../../tests/fixtures/local_execution_evidence.v2.json");
    let fixture: EvidenceV2Fixture = serde_json::from_str(RAW).expect("v2 fixture parses");

    assert!(matches!(
        &fixture.process,
        ExecutionEvidence::LocalProcessV2(_)
    ));
    assert!(matches!(
        &fixture.workspace_read,
        ExecutionEvidence::LocalWorkspaceReadV2(_)
    ));
    assert!(matches!(
        &fixture.workspace_edit,
        ExecutionEvidence::LocalWorkspaceEditV2(_)
    ));
    fixture
        .process
        .validate_local(&context("exec-1", "exec_command", "ok"))
        .expect("fixture process branch validates");
    fixture
        .workspace_read
        .validate_local(&context("read-1", "read_file", "ok"))
        .expect("fixture workspace-read branch validates");
    fixture
        .workspace_edit
        .validate_local(&context("edit-1", "edit_file", "ok"))
        .expect("fixture workspace-edit branch validates");
    assert_eq!(serde_json::to_string(&fixture).unwrap(), compact_json(RAW));
    assert!(!RAW.contains("arguments"));
    assert!(!RAW.contains("content"));
    assert!(!RAW.contains("secret"));
}

fn compact_json(raw: &str) -> String {
    let mut output = String::with_capacity(raw.len());
    let mut in_string = false;
    let mut escaped = false;
    for character in raw.chars() {
        if in_string {
            output.push(character);
            if escaped {
                escaped = false;
            } else if character == '\\' {
                escaped = true;
            } else if character == '"' {
                in_string = false;
            }
        } else if character == '"' {
            output.push(character);
            in_string = true;
        } else if !character.is_whitespace() {
            output.push(character);
        }
    }
    output
}

#[test]
fn wire_parser_rejects_duplicate_unknown_and_cross_source_fields() {
    let duplicate = r#"{"v":1,"v":1,"attempt_ref":{"session_id":"s","run_id":"r","tool_started_sequence":1},"target_ref":{"target_id":"local","kind":"local","scope":"current_runtime_only"},"source":"local_process_observation","observation":{"exit_code":0,"rendered_output_bytes":0,"output_truncated":false}}"#;
    assert!(serde_json::from_str::<ExecutionEvidence>(duplicate).is_err());

    let mut unknown = serde_json::to_value(legacy_evidence()).unwrap();
    unknown["unexpected"] = json!(true);
    assert!(serde_json::from_value::<ExecutionEvidence>(unknown).is_err());

    let workspace = ExecutionEvidence::local_workspace_read_v2(
        invocation(4),
        WorkspaceReadToolName::ReadFile,
        "ok",
        false,
    );
    let mut crossed = serde_json::to_value(workspace).unwrap();
    crossed["source"] = json!("local_process_observation");
    assert!(serde_json::from_value::<ExecutionEvidence>(crossed).is_err());

    let process = ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(4)),
        "ok",
        false,
    );
    let nested = serde_json::to_string(&process).unwrap().replace(
        r#""tool_call_id":"call-1""#,
        r#""tool_call_id":"call-1","tool_call_id":"call-1""#,
    );
    assert!(serde_json::from_str::<ExecutionEvidence>(&nested).is_err());
}

#[test]
fn legacy_process_v1_still_validates_the_existing_journal_binding() {
    let evidence = legacy_evidence();
    evidence
        .validate_local(&context("call-1", "exec_command", "ok"))
        .expect("legacy evidence remains valid");

    let mut wrong_version = evidence;
    let ExecutionEvidence::LocalProcessV1(value) = &mut wrong_version else {
        panic!("legacy variant")
    };
    value.v = 2;
    assert!(
        wrong_version
            .validate_local(&context("call-1", "exec_command", "ok"))
            .is_err()
    );
}

#[test]
fn process_v2_binds_the_complete_v2_attempt() {
    let attempt = ExecutionAttemptV2::local_process_with_environment(
        invocation(4),
        EnvironmentDigest::Captured {
            algorithm: "sha256".into(),
            sha256: "a".repeat(64),
            entry_count: 2,
        },
    );
    let evidence = ExecutionEvidence::local_process_v2(attempt, "ok", false);
    evidence
        .validate_local(&context("call-1", "exec_command", "ok"))
        .expect("complete process attempt is valid");

    let encoded = serde_json::to_string(&evidence).unwrap();
    assert!(!encoded.contains("secret"));
    assert!(!encoded.contains("argv"));
    assert!(!encoded.contains("path"));
}

#[test]
fn process_v2_rejects_call_environment_effect_and_artifact_drift() {
    let base = ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(4)),
        "ok",
        false,
    );
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.tool_invocation.tool_call_id = "other".into();
    });
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.environment_digest = EnvironmentDigest::Captured {
            algorithm: "sha256".into(),
            sha256: "X".repeat(64),
            entry_count: 1,
        };
    });
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.environment_digest = EnvironmentDigest::NotCaptured {
            reason: EnvironmentNotCapturedReason::WorkspaceReadHasNoChildProcessEnvironment,
        };
    });
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.effect.classification = EffectClassification::ReadOnly;
    });
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.target.target_ref.target_id = "other".into();
    });
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.target.adapter_id = "other".into();
    });
    assert_process_mutation_invalid(base.clone(), drift_adapter_version);
    assert_process_mutation_invalid(base.clone(), |value| value.attempt.target.v = 0);
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.placement_constraint.target_required.target_id = "other".into();
    });
    assert_process_mutation_invalid(base.clone(), |value| value.attempt.v = 1);
    assert_process_mutation_invalid(base.clone(), |value| {
        value.attempt.output_artifacts.push(test_artifact());
    });
    assert_process_mutation_invalid(base.clone(), |value| {
        value.observation.rendered_output_digest.algorithm = "sha512".into();
    });
    assert_process_mutation_invalid(base, |value| {
        value.attempt.input_artifacts.push(test_artifact());
    });
}

fn drift_adapter_version(value: &mut LocalProcessEvidenceV2) {
    value.attempt.target.adapter_version = "2".into();
}

fn test_artifact() -> crate::execution::fabric::ArtifactRef {
    crate::execution::fabric::ArtifactRef {
        artifact_id: "a".into(),
        sha256: "b".repeat(64),
        media_type: "application/octet-stream".into(),
        size_bytes: 1,
    }
}

fn assert_process_mutation_invalid(
    mut evidence: ExecutionEvidence,
    mutate: impl FnOnce(&mut LocalProcessEvidenceV2),
) {
    let ExecutionEvidence::LocalProcessV2(value) = &mut evidence else {
        panic!("process v2 variant")
    };
    mutate(value);
    assert!(
        evidence
            .validate_local(&context("call-1", "exec_command", "ok"))
            .is_err()
    );
}

#[test]
fn workspace_read_v2_binds_tool_call_attempt_and_output() {
    for (tool, event_name) in [
        (WorkspaceReadToolName::ListFiles, "list_files"),
        (WorkspaceReadToolName::SearchText, "search_text"),
        (WorkspaceReadToolName::ReadFile, "read_file"),
    ] {
        let evidence = ExecutionEvidence::local_workspace_read_v2(invocation(4), tool, "ok", false);
        evidence
            .validate_local(&context("call-1", event_name, "ok"))
            .expect("workspace-read evidence is valid");
    }
}

#[test]
fn workspace_read_v2_rejects_all_attempt_and_envelope_drift() {
    let base = ExecutionEvidence::local_workspace_read_v2(
        invocation(4),
        WorkspaceReadToolName::ReadFile,
        "ok",
        false,
    );
    assert_workspace_mutation_invalid(base.clone(), |value| {
        value.attempt.target.target_ref.target_id = "other".into();
    });
    assert_workspace_mutation_invalid(base.clone(), |value| {
        value.attempt.placement_constraint.target_required.target_id = "other".into();
    });
    assert_workspace_mutation_invalid(base.clone(), |value| {
        value.attempt.effect.capability = Capability::Process;
    });
    assert_workspace_mutation_invalid(base.clone(), |value| {
        value.attempt.environment_digest = EnvironmentDigest::NotCaptured {
            reason: EnvironmentNotCapturedReason::LocalProcessDigestUnavailable,
        };
    });
    assert_workspace_mutation_invalid(base.clone(), |value| {
        value.attempt.v = 1;
    });
    assert_workspace_mutation_invalid(base.clone(), |value| {
        value.attempt.input_artifacts.push(test_artifact());
    });
    assert_workspace_mutation_invalid(base.clone(), |value| {
        value.attempt.output_artifacts.push(test_artifact());
    });
    assert_workspace_mutation_invalid(base, |value| {
        value.observation.rendered_output_bytes = 3;
    });
}

fn assert_workspace_mutation_invalid(
    mut evidence: ExecutionEvidence,
    mutate: impl FnOnce(&mut LocalWorkspaceReadEvidenceV2),
) {
    let ExecutionEvidence::LocalWorkspaceReadV2(value) = &mut evidence else {
        panic!("workspace-read v2 variant")
    };
    mutate(value);
    assert!(
        evidence
            .validate_local(&context("call-1", "read_file", "ok"))
            .is_err()
    );
}

#[test]
fn evidence_rejects_error_tool_name_sequence_and_truncation_drift() {
    let evidence = ExecutionEvidence::local_workspace_read_v2(
        invocation(4),
        WorkspaceReadToolName::ReadFile,
        "ok",
        false,
    );
    let mut error = context("call-1", "read_file", "ok");
    error.is_error = true;
    assert!(evidence.validate_local(&error).is_err());
    assert!(
        evidence
            .validate_local(&context("call-1", "search_text", "ok"))
            .is_err()
    );
    assert!(
        evidence
            .validate_local(&context("other", "read_file", "ok"))
            .is_err()
    );
    let mut sequence = context("call-1", "read_file", "ok");
    sequence.finished_sequence = 6;
    assert!(evidence.validate_local(&sequence).is_err());
    let mut truncated = context("call-1", "read_file", "ok");
    truncated.truncated = true;
    assert!(evidence.validate_local(&truncated).is_err());
}

#[test]
fn v2_output_digest_rejects_same_length_substitution() {
    let process = ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(4)),
        "ok",
        false,
    );
    let workspace = ExecutionEvidence::local_workspace_read_v2(
        invocation(4),
        WorkspaceReadToolName::ReadFile,
        "ok",
        false,
    );
    assert!(
        process
            .validate_local(&context("call-1", "exec_command", "no"))
            .is_err()
    );
    assert!(
        workspace
            .validate_local(&context("call-1", "read_file", "no"))
            .is_err()
    );
}

#[test]
fn v2_parser_rejects_unknown_nested_fields_reasons_and_exit_code() {
    let process = ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(4)),
        "ok",
        false,
    );
    let mut unknown_environment = serde_json::to_value(&process).unwrap();
    unknown_environment["attempt"]["environment_digest"]["workspace_content"] = json!("TOPSECRET");
    assert!(serde_json::from_value::<ExecutionEvidence>(unknown_environment).is_err());

    let mut unknown_reason = serde_json::to_value(&process).unwrap();
    unknown_reason["attempt"]["environment_digest"]["reason"] = json!("TOPSECRET");
    assert!(serde_json::from_value::<ExecutionEvidence>(unknown_reason).is_err());

    let mut legacy_exit_field = serde_json::to_value(process).unwrap();
    legacy_exit_field["observation"]["exit_code"] = json!(0);
    assert!(serde_json::from_value::<ExecutionEvidence>(legacy_exit_field).is_err());

    let mut unknown_status = serde_json::to_value(ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(4)),
        "ok",
        false,
    ))
    .unwrap();
    unknown_status["attempt"]["target"]["status"] = json!("not_ready");
    assert!(serde_json::from_value::<ExecutionEvidence>(unknown_status).is_err());
}

#[test]
fn untagged_branches_remain_semantically_closed() {
    let invalid_process = ExecutionEvidence::LocalProcessV2(Box::new(LocalProcessEvidenceV2 {
        v: EXECUTION_EVIDENCE_V1,
        attempt: ExecutionAttemptV2::local_process(invocation(4)),
        source: LocalProcessEvidenceSource::LocalProcessObservation,
        observation: LocalProcessObservationV2 {
            rendered_output_bytes: 2,
            rendered_output_digest: RenderedOutputDigest {
                algorithm: "sha256".into(),
                sha256: "2689367b205c16ce32ed4200942b8b8b1e262dfc70d9bc9fbc77c49699a4f1df".into(),
            },
            output_truncated: false,
        },
    }));
    assert!(
        invalid_process
            .validate_local(&context("call-1", "exec_command", "ok"))
            .is_err()
    );

    let value = serde_json::to_value(legacy_evidence()).unwrap();
    let parsed: ExecutionEvidence = serde_json::from_value(value).unwrap();
    assert!(matches!(
        parsed,
        ExecutionEvidence::LocalProcessV1(LocalProcessEvidenceV1 { .. })
    ));
}

#[test]
fn wire_parser_rejects_unknown_mobility_for_both_v2_sources() {
    let process = ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(4)),
        "ok",
        false,
    );
    let workspace = ExecutionEvidence::local_workspace_read_v2(
        invocation(4),
        WorkspaceReadToolName::ReadFile,
        "ok",
        false,
    );
    for mut value in [
        serde_json::to_value(process).unwrap(),
        serde_json::to_value(workspace).unwrap(),
    ] {
        value["attempt"]["mobility"] = json!("portable");
        assert!(serde_json::from_value::<ExecutionEvidence>(value).is_err());
    }
}

mod workspace_edit_tests;
