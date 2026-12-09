use serde_json::json;

use super::super::{ExecutionEvidence, LocalWorkspaceEditEvidenceV2};
use super::{context, invocation, test_artifact};
use crate::Capability;
use crate::execution::fabric::{
    EffectClassification, EnvironmentDigest, EnvironmentNotCapturedReason, ExecutionAttemptV2,
};

fn evidence(output: &str) -> ExecutionEvidence {
    ExecutionEvidence::local_workspace_edit_v2(invocation(4), output, false)
}

fn assert_edit_mutation_invalid(
    mut evidence: ExecutionEvidence,
    mutate: impl FnOnce(&mut LocalWorkspaceEditEvidenceV2),
) {
    let ExecutionEvidence::LocalWorkspaceEditV2(value) = &mut evidence else {
        panic!("workspace-edit v2 variant")
    };
    mutate(value);
    assert!(
        evidence
            .validate_local(&context("call-1", "edit_file", "ok"))
            .is_err()
    );
}

#[test]
fn workspace_edit_v2_binds_exact_attempt_and_rendered_output() {
    let output = concat!(
        r#"{"path":"/secret/path","old":"old-secret","new":"new-secret","#,
        r#"credential":"credential-secret","before_sha256":"before-secret"}"#,
    );
    let evidence = evidence(output);
    evidence
        .validate_local(&context("call-1", "edit_file", output))
        .expect("workspace-edit evidence validates");

    let encoded = serde_json::to_string(&evidence).expect("evidence serializes");
    for secret in [
        "/secret/path",
        "old-secret",
        "new-secret",
        "credential-secret",
        "before-secret",
    ] {
        assert!(!encoded.contains(secret));
    }
}

#[test]
fn workspace_edit_v2_rejects_identity_and_sequence_drift() {
    let base = evidence("ok");
    assert_edit_mutation_invalid(base.clone(), |value| value.v = 1);
    assert_edit_mutation_invalid(base.clone(), |value| value.attempt.v = 1);
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.attempt_ref.session_id = "other".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.attempt_ref.run_id = "other".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.attempt_ref.tool_started_sequence = 3;
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.tool_invocation.session_id = "other".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.tool_invocation.run_id = "other".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.tool_invocation.tool_call_id = "other".into();
    });
    assert_edit_mutation_invalid(base, |value| {
        value.attempt.tool_invocation.tool_started_sequence = 3;
    });
}

#[test]
fn workspace_edit_v2_rejects_target_environment_and_effect_drift() {
    let base = evidence("ok");
    assert_edit_mutation_invalid(base.clone(), |value| value.attempt.target.v = 0);
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.target.target_ref.target_id = "other".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.target.adapter_id = "forge.workspace_read.local".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.target.adapter_version = "2".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.placement_constraint.target_required.target_id = "other".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.environment_digest = EnvironmentDigest::NotCaptured {
            reason: EnvironmentNotCapturedReason::WorkspaceReadHasNoChildProcessEnvironment,
        };
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.effect.capability = Capability::WorkspaceRead;
    });
    assert_edit_mutation_invalid(base, |value| {
        value.attempt.effect.classification = EffectClassification::ReadOnly;
    });
}

#[test]
fn workspace_edit_v2_rejects_artifact_and_observation_drift() {
    let base = evidence("ok");
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.input_artifacts.push(test_artifact());
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.attempt.output_artifacts.push(test_artifact());
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.observation.rendered_output_bytes = 3;
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.observation.rendered_output_digest.algorithm = "sha512".into();
    });
    assert_edit_mutation_invalid(base.clone(), |value| {
        value.observation.rendered_output_digest.sha256 = "a".repeat(64);
    });
    assert_edit_mutation_invalid(base, |value| {
        value.observation.output_truncated = true;
    });
}

#[test]
fn workspace_edit_v2_rejects_envelope_and_output_drift() {
    let evidence = evidence("ok");
    for (call_id, tool_name, output) in [
        ("other", "edit_file", "ok"),
        ("call-1", "read_file", "ok"),
        ("call-1", "edit_file", "no"),
    ] {
        assert!(
            evidence
                .validate_local(&context(call_id, tool_name, output))
                .is_err()
        );
    }
    let mut sequence = context("call-1", "edit_file", "ok");
    sequence.finished_sequence = 6;
    assert!(evidence.validate_local(&sequence).is_err());
    let mut error = context("call-1", "edit_file", "ok");
    error.is_error = true;
    assert!(evidence.validate_local(&error).is_err());
    let mut truncated = context("call-1", "edit_file", "ok");
    truncated.truncated = true;
    assert!(evidence.validate_local(&truncated).is_err());
}

#[test]
fn workspace_edit_v2_parser_rejects_cross_branch_and_unknown_fields() {
    let edit = evidence("ok");
    let mut source = serde_json::to_value(&edit).unwrap();
    source["source"] = json!("local_workspace_read_observation");
    assert!(serde_json::from_value::<ExecutionEvidence>(source).is_err());

    let mut tool = serde_json::to_value(&edit).unwrap();
    tool["tool_name"] = json!("read_file");
    assert!(serde_json::from_value::<ExecutionEvidence>(tool).is_err());

    let mut unknown = serde_json::to_value(&edit).unwrap();
    unknown["workspace_content"] = json!("secret");
    assert!(serde_json::from_value::<ExecutionEvidence>(unknown).is_err());

    for field in ["status", "mobility"] {
        let mut value = serde_json::to_value(&edit).unwrap();
        let target = if field == "status" {
            &mut value["attempt"]["target"][field]
        } else {
            &mut value["attempt"][field]
        };
        *target = json!("unknown");
        assert!(serde_json::from_value::<ExecutionEvidence>(value).is_err());
    }
}

#[test]
fn process_v2_rejects_workspace_edit_environment_reason() {
    let mut process = ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(4)),
        "ok",
        false,
    );
    let ExecutionEvidence::LocalProcessV2(value) = &mut process else {
        panic!("process v2 variant")
    };
    value.attempt.environment_digest = EnvironmentDigest::NotCaptured {
        reason: EnvironmentNotCapturedReason::WorkspaceEditHasNoChildProcessEnvironment,
    };
    assert!(
        process
            .validate_local(&context("call-1", "exec_command", "ok"))
            .is_err()
    );
}

#[test]
fn workspace_edit_v2_never_accepts_truncated_success() {
    let evidence = ExecutionEvidence::local_workspace_edit_v2(invocation(4), "ok", true);
    let mut context = context("call-1", "edit_file", "ok");
    context.truncated = true;
    assert!(evidence.validate_local(&context).is_err());
}
