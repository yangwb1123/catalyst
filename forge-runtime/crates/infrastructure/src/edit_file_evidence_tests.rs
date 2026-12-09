use std::{fs, path::Path};

use forge_runtime_domain::{
    AgentTool, Cancellation, TOOL_EFFECT_UNCERTAIN_CODE, ToolContext, ToolError, ToolOutput,
    WorkspaceReadFactory as _,
    execution::fabric::{ExecutionEvidence, ToolInvocationRef},
};
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use tempfile::TempDir;

use crate::{CapStdWorkspaceFactory, EditFileTool};

fn context(root: &Path) -> ToolContext {
    ToolContext {
        workspace: CapStdWorkspaceFactory
            .open(root)
            .expect("workspace capability"),
        cancellation: Cancellation::default(),
        max_output_bytes: 4096,
    }
}

fn invocation(call_id: &str, sequence: u64) -> ToolInvocationRef {
    ToolInvocationRef {
        session_id: "session-edit-evidence".into(),
        run_id: "run-edit-evidence".into(),
        tool_call_id: call_id.into(),
        tool_started_sequence: sequence,
    }
}

fn evidence_value(result: &forge_runtime_domain::ToolExecutionResult) -> Value {
    serde_json::to_value(
        result
            .execution_evidence
            .as_ref()
            .expect("successful edit evidence"),
    )
    .expect("evidence serializes")
}

fn assert_edit_evidence(value: &Value, output: &ToolOutput, call_id: &str) {
    assert_eq!(value["v"], 2);
    assert_eq!(value["tool_name"], "edit_file");
    assert_eq!(value["source"], "local_workspace_edit_observation");
    assert_eq!(
        value["attempt"]["target"]["adapter_id"],
        "forge.workspace_edit.local"
    );
    assert_eq!(value["attempt"]["effect"]["capability"], "workspace_write");
    assert_eq!(value["attempt"]["tool_invocation"]["tool_call_id"], call_id);
    assert_eq!(value["attempt"]["input_artifacts"], json!([]));
    assert_eq!(value["attempt"]["output_artifacts"], json!([]));
    assert_eq!(value["observation"]["output_truncated"], false);
    assert_eq!(
        value["observation"]["rendered_output_bytes"],
        output.content.len()
    );
    assert_eq!(
        value["observation"]["rendered_output_digest"]["sha256"],
        format!("{:x}", Sha256::digest(output.content.as_bytes()))
    );
}

#[tokio::test]
async fn replacement_emits_content_free_workspace_edit_v2() {
    let root = TempDir::new().expect("temporary workspace");
    fs::create_dir(root.path().join("private-path")).expect("fixture directory");
    fs::write(
        root.path().join("private-path/note.txt"),
        "old-private-text",
    )
    .expect("fixture file");
    let tool = EditFileTool::open(root.path()).expect("edit tool");
    let result = tool
        .execute_with_invocation_evidence(
            json!({
                "path": "private-path/note.txt",
                "old_text": "old-private-text",
                "new_text": "new-private-credential"
            }),
            context(root.path()),
            invocation("replace-edit", 8),
        )
        .await
        .expect("replacement succeeds");

    let value = evidence_value(&result);
    assert_edit_evidence(&value, &result.output, "replace-edit");
    let encoded = serde_json::to_string(&value).expect("evidence encodes");
    for private in [
        "private-path",
        "note.txt",
        "old-private-text",
        "new-private-credential",
    ] {
        assert!(!encoded.contains(private));
    }
}

#[tokio::test]
async fn creation_emits_workspace_edit_v2_and_preserves_output() {
    let root = TempDir::new().expect("temporary workspace");
    let tool = EditFileTool::open(root.path()).expect("edit tool");
    let result = tool
        .execute_with_invocation_evidence(
            json!({"path": "created.txt", "new_text": "created-content"}),
            context(root.path()),
            invocation("create-edit", 12),
        )
        .await
        .expect("creation succeeds");

    assert_eq!(
        fs::read_to_string(root.path().join("created.txt")).unwrap(),
        "created-content"
    );
    let value = evidence_value(&result);
    assert_edit_evidence(&value, &result.output, "create-edit");
    let output: Value = serde_json::from_str(&result.output.content).expect("edit output");
    assert_eq!(output["path"], "created.txt");
    assert_eq!(output["before_sha256"], Value::Null);
}

#[tokio::test]
async fn direct_execute_keeps_the_output_only_contract() {
    let direct_root = TempDir::new().expect("direct workspace");
    let evidence_root = TempDir::new().expect("evidence workspace");
    for root in [&direct_root, &evidence_root] {
        fs::write(root.path().join("note.txt"), "before").expect("fixture file");
    }
    let arguments = json!({"path": "note.txt", "old_text": "before", "new_text": "after"});
    let direct = EditFileTool::open(direct_root.path())
        .unwrap()
        .execute(arguments.clone(), context(direct_root.path()))
        .await
        .expect("direct edit");
    let evidenced = EditFileTool::open(evidence_root.path())
        .unwrap()
        .execute_with_invocation_evidence(
            arguments,
            context(evidence_root.path()),
            invocation("same-output", 16),
        )
        .await
        .expect("evidenced edit");

    assert_eq!(evidenced.output, direct);
    assert!(evidenced.execution_evidence.is_some());
}

#[tokio::test]
async fn errors_cancellation_and_uncertainty_remain_evidenceless() {
    let root = TempDir::new().expect("temporary workspace");
    let tool = EditFileTool::open(root.path()).expect("edit tool");
    let invalid = tool
        .execute_with_invocation_evidence(
            json!({"path": "../escape", "new_text": "x"}),
            context(root.path()),
            invocation("invalid-edit", 20),
        )
        .await
        .expect_err("invalid path stays an error");
    let cancelled = context(root.path());
    cancelled.cancellation.cancel();
    let cancelled = tool
        .execute_with_invocation_evidence(
            json!({"path": "cancelled.txt", "new_text": "x"}),
            cancelled,
            invocation("cancelled-edit", 22),
        )
        .await
        .expect_err("cancelled edit stays an error");
    let uncertain = crate::edit_file_evidence::attach(
        Box::pin(async { Err(ToolError::new(TOOL_EFFECT_UNCERTAIN_CODE, "uncertain")) }),
        invocation("uncertain-edit", 24),
    )
    .await
    .expect_err("uncertain edit stays an error");

    assert_eq!(invalid.code, "invalid_path");
    assert_eq!(cancelled.code, "cancelled");
    assert_eq!(uncertain.code, TOOL_EFFECT_UNCERTAIN_CODE);
}

#[test]
fn evidence_type_remains_closed_to_workspace_edit_variant() {
    let evidence = ExecutionEvidence::local_workspace_edit_v2(
        invocation("closed-edit", 28),
        "rendered-output",
        false,
    );
    let value = serde_json::to_value(evidence).expect("evidence serializes");
    assert_eq!(value["tool_name"], "edit_file");
    assert_eq!(value["source"], "local_workspace_edit_observation");
}
