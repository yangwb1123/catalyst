use std::{fs, path::Path};

use forge_runtime_domain::{
    AgentTool, Cancellation, ToolContext, ToolOutput, WorkspaceReadFactory as _,
    execution::fabric::{ExecutionEvidence, ToolInvocationRef},
};
use serde_json::json;
use tempfile::TempDir;

use crate::{CapStdWorkspaceFactory, ListFilesTool, ReadFileTool, SearchTextTool};

fn context(root: &Path, max_output_bytes: usize) -> ToolContext {
    ToolContext {
        workspace: CapStdWorkspaceFactory
            .open(root)
            .expect("workspace capability"),
        cancellation: Cancellation::default(),
        max_output_bytes,
    }
}

fn invocation(call_id: &str, sequence: u64) -> ToolInvocationRef {
    ToolInvocationRef {
        session_id: "session-1".into(),
        run_id: "run-1".into(),
        tool_call_id: call_id.into(),
        tool_started_sequence: sequence,
    }
}

fn assert_evidence(
    evidence: &ExecutionEvidence,
    tool_name: &str,
    invocation: &ToolInvocationRef,
    output: &ToolOutput,
) {
    let value = serde_json::to_value(evidence).expect("evidence serializes");
    let encoded = serde_json::to_string(&value).expect("evidence encodes");
    assert_eq!(value["v"], 2);
    assert_eq!(value["source"], "local_workspace_read_observation");
    assert_eq!(value["tool_name"].as_str(), Some(tool_name));
    assert_eq!(
        value["attempt"]["tool_invocation"]["tool_call_id"],
        invocation.tool_call_id
    );
    assert_eq!(value["attempt"]["effect"]["capability"], "workspace_read");
    assert_eq!(value["attempt"]["effect"]["classification"], "read_only");
    assert_eq!(value["attempt"]["input_artifacts"], json!([]));
    assert_eq!(value["attempt"]["output_artifacts"], json!([]));
    assert_eq!(
        value["observation"]["rendered_output_bytes"],
        json!(output.content.len())
    );
    assert_eq!(value["observation"]["output_truncated"], output.truncated);
    assert!(!encoded.contains(output.content.as_str()));
}

fn encoded_evidence(evidence: &ExecutionEvidence) -> String {
    serde_json::to_string(evidence).expect("evidence encodes")
}

#[tokio::test]
async fn list_files_evidence_preserves_output_and_truncation() {
    let root = TempDir::new().expect("temporary workspace");
    for name in [
        "a-very-long-name.txt",
        "b-very-long-name.txt",
        "c-very-long-name.txt",
    ] {
        fs::write(root.path().join(name), name).expect("fixture file");
    }
    let tool = ListFilesTool::open(root.path()).expect("list tool");
    let arguments = json!({});
    let direct = tool
        .execute(arguments.clone(), context(root.path(), 220))
        .await
        .expect("direct listing");
    let invocation = invocation("list-1", 4);
    let result = tool
        .execute_with_invocation_evidence(arguments, context(root.path(), 220), invocation.clone())
        .await
        .expect("evidence listing");

    assert_eq!(result.output, direct);
    assert!(result.output.truncated);
    assert_evidence(
        result.execution_evidence.as_ref().unwrap(),
        "list_files",
        &invocation,
        &direct,
    );
    let encoded = encoded_evidence(result.execution_evidence.as_ref().unwrap());
    for name in [
        "a-very-long-name.txt",
        "b-very-long-name.txt",
        "c-very-long-name.txt",
    ] {
        assert!(!encoded.contains(name));
    }
}

#[tokio::test]
async fn search_text_evidence_preserves_the_literal_search_output() {
    let root = TempDir::new().expect("temporary workspace");
    fs::write(root.path().join("note.txt"), "needle\n").expect("fixture file");
    let tool = SearchTextTool::open(root.path()).expect("search tool");
    let arguments = json!({"query": "needle"});
    let direct = tool
        .execute(arguments.clone(), context(root.path(), 4096))
        .await
        .expect("direct search");
    let invocation = invocation("search-1", 7);
    let result = tool
        .execute_with_invocation_evidence(arguments, context(root.path(), 4096), invocation.clone())
        .await
        .expect("evidence search");

    assert_eq!(result.output, direct);
    assert_evidence(
        result.execution_evidence.as_ref().unwrap(),
        "search_text",
        &invocation,
        &direct,
    );
    let encoded = encoded_evidence(result.execution_evidence.as_ref().unwrap());
    assert!(!encoded.contains("note.txt"));
    assert!(!encoded.contains("needle"));
}

#[tokio::test]
async fn read_file_evidence_preserves_output_without_persisting_content() {
    let root = TempDir::new().expect("temporary workspace");
    fs::write(root.path().join("note.txt"), "private workspace text").expect("fixture file");
    let arguments = json!({"path": "note.txt"});
    let direct = ReadFileTool
        .execute(arguments.clone(), context(root.path(), 4096))
        .await
        .expect("direct read");
    let invocation = invocation("read-1", 10);
    let result = ReadFileTool
        .execute_with_invocation_evidence(arguments, context(root.path(), 4096), invocation.clone())
        .await
        .expect("evidence read");

    assert_eq!(result.output, direct);
    assert_evidence(
        result.execution_evidence.as_ref().unwrap(),
        "read_file",
        &invocation,
        &direct,
    );
    let encoded = encoded_evidence(result.execution_evidence.as_ref().unwrap());
    assert!(!encoded.contains("note.txt"));
    assert!(!encoded.contains("private workspace text"));
}

#[tokio::test]
async fn allowlisted_read_uses_the_same_evidence_and_keeps_errors_evidenceless() {
    let root = TempDir::new().expect("temporary workspace");
    fs::write(root.path().join("allowed.txt"), "allowed").expect("allowed fixture");
    fs::write(root.path().join("denied.txt"), "denied").expect("denied fixture");
    let tool = ReadFileTool::restricted(["allowed.txt".to_owned()]);
    let direct = tool
        .execute(json!({"path": "allowed.txt"}), context(root.path(), 4096))
        .await
        .expect("direct allowlisted read");
    let invocation = invocation("allowlisted-1", 12);
    let result = tool
        .execute_with_invocation_evidence(
            json!({"path": "allowed.txt"}),
            context(root.path(), 4096),
            invocation.clone(),
        )
        .await
        .expect("allowlisted read");
    let denied = tool
        .execute_with_invocation_evidence(
            json!({"path": "denied.txt"}),
            context(root.path(), 4096),
            invocation.clone(),
        )
        .await;

    assert_eq!(result.output, direct);
    assert_evidence(
        result.execution_evidence.as_ref().unwrap(),
        "read_file",
        &invocation,
        &result.output,
    );
    let encoded = encoded_evidence(result.execution_evidence.as_ref().unwrap());
    for private in ["allowed.txt", "denied.txt", "allowed", "denied"] {
        assert!(!encoded.contains(private));
    }
    let denied = denied.expect_err("non-allowlisted path stays an error");
    assert_eq!(denied.code, "path_not_allowlisted");
    assert_eq!(
        denied.message,
        "path was not explicitly allowed for this run"
    );
}

#[tokio::test]
async fn workspace_read_evidence_wrapper_preserves_cancellation_error() {
    let root = TempDir::new().expect("temporary workspace");
    fs::write(root.path().join("note.txt"), "content").expect("fixture file");
    let context = context(root.path(), 4096);
    context.cancellation.cancel();

    let error = ReadFileTool
        .execute_with_invocation_evidence(
            json!({"path": "note.txt"}),
            context,
            invocation("cancelled-read", 14),
        )
        .await
        .expect_err("cancelled read stays an error");

    assert_eq!(error.code, "cancelled");
    assert_eq!(error.message, "run was cancelled");
}
