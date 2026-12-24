use std::path::PathBuf;

use forge_runtime_domain::RunInspection;
use rusqlite::{Connection, params};
use serde_json::{Value, json};

use super::*;

#[derive(Clone, Copy, Debug)]
enum EvidenceKind {
    Process,
    WorkspaceRead,
    WorkspaceEdit,
}

#[derive(Clone, Copy, Debug)]
enum EvidenceDrift {
    Digest,
    Target,
    Call,
}

const KINDS: [EvidenceKind; 3] = [
    EvidenceKind::Process,
    EvidenceKind::WorkspaceRead,
    EvidenceKind::WorkspaceEdit,
];
const DRIFTS: [EvidenceDrift; 3] = [
    EvidenceDrift::Digest,
    EvidenceDrift::Target,
    EvidenceDrift::Call,
];

#[test]
fn invalid_v2_append_preserves_the_full_pending_journal() {
    for kind in KINDS {
        let (fixture, valid) = started_fixture(kind);
        let before = fixture.store.inspect_run("run-1").expect("pending prefix");
        assert!(matches!(
            before.recovery.state,
            RunRecoveryState::PendingTool { .. }
        ));
        let mut completed = before.events.clone();
        completed.push(valid.clone());
        RunInspection::validate(before.run.clone(), completed).expect("valid control prefix");

        for drift in DRIFTS {
            let invalid = drifted_event(&valid, drift);
            let error = fixture
                .store
                .append_event(&invalid)
                .expect_err("invalid evidence");
            assert!(
                matches!(error, RunStoreError::Conflict { message, .. }
                    if message.contains("execution evidence")),
                "{kind:?}/{drift:?} must fail evidence validation"
            );
            assert_eq!(fixture.store.inspect_run("run-1").unwrap(), before);
        }

        fixture
            .store
            .append_event(&valid)
            .expect("valid evidence still appends");
        assert!(matches!(
            fixture.store.inspect_run("run-1").unwrap().resume_point(),
            Ok(RunResumePoint::CommitToolMessage { .. })
        ));
    }
}

#[test]
fn copied_hub_rejects_persisted_v2_digest_target_and_call_corruption() {
    for kind in KINDS {
        let (fixture, valid) = started_fixture(kind);
        fixture
            .store
            .append_event(&valid)
            .expect("valid finished event");
        let before = fixture
            .store
            .inspect_run("run-1")
            .expect("valid source prefix");

        for (index, drift) in DRIFTS.into_iter().enumerate() {
            let (database, copied) = copy_hub(&fixture, index);
            assert_eq!(copied.inspect_run("run-1").unwrap(), before);
            corrupt_stored_event(&database, drift);
            let error = copied.inspect_run("run-1").expect_err("corrupt evidence");
            assert!(
                matches!(error, RunStoreError::Corrupt { message }
                    if message.contains("execution evidence")),
                "{kind:?}/{drift:?} must fail evidence validation"
            );
            assert_eq!(fixture.store.inspect_run("run-1").unwrap(), before);
        }
    }
}

fn started_fixture(kind: EvidenceKind) -> (Fixture, RuntimeEvent) {
    let fixture = Fixture::new();
    fixture
        .store
        .begin_run(&fixture.begin("run-key"))
        .expect("begin");
    let mut call = tool_call();
    match kind {
        EvidenceKind::Process => {
            call.name = "exec_command".into();
            call.arguments = json!({"program": "printf", "argv": ["ok"]});
        }
        EvidenceKind::WorkspaceEdit => {
            call.name = "edit_file".into();
            call.arguments = json!({"path": "note.txt", "new_text": "ok"});
        }
        EvidenceKind::WorkspaceRead => {}
    }
    append_event(&fixture, 1, run_started());
    append_event(&fixture, 2, current_user());
    append_event(&fixture, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    append_event(&fixture, 4, assistant("observe", vec![call.clone()]));
    append_event(
        &fixture,
        5,
        RuntimeEventKind::ToolStarted { call: call.clone() },
    );
    let evidence = evidence(&fixture, &call, kind);
    let finished = fixture.event(
        6,
        RuntimeEventKind::ToolFinished {
            call_id: call.id,
            name: call.name,
            output: "ok".into(),
            is_error: false,
            truncated: false,
            process_exit: None,
            execution_evidence: Some(evidence),
        },
    );
    (fixture, finished)
}

fn evidence(fixture: &Fixture, call: &ToolCall, kind: EvidenceKind) -> ExecutionEvidence {
    let invocation = ToolInvocationRef {
        session_id: fixture.conversation_id.clone(),
        run_id: "run-1".into(),
        tool_call_id: call.id.clone(),
        tool_started_sequence: 5,
    };
    match kind {
        EvidenceKind::Process => ExecutionEvidence::local_process_v2(
            ExecutionAttemptV2::local_process(invocation),
            "ok",
            false,
        ),
        EvidenceKind::WorkspaceRead => ExecutionEvidence::local_workspace_read_v2(
            invocation,
            WorkspaceReadToolName::ReadFile,
            "ok",
            false,
        ),
        EvidenceKind::WorkspaceEdit => {
            ExecutionEvidence::local_workspace_edit_v2(invocation, "ok", false)
        }
    }
}

fn drifted_event(event: &RuntimeEvent, drift: EvidenceDrift) -> RuntimeEvent {
    let mut value = serde_json::to_value(event).expect("event value");
    drift_evidence(&mut value, drift);
    serde_json::from_value(value).expect("drift remains well-formed v2 wire")
}

fn drift_evidence(event: &mut Value, drift: EvidenceDrift) {
    let (pointer, value) = match drift {
        EvidenceDrift::Digest => (
            "/execution_evidence/observation/rendered_output_digest/sha256",
            json!("0".repeat(64)),
        ),
        EvidenceDrift::Target => (
            "/execution_evidence/attempt/target/target_ref/target_id",
            json!("other"),
        ),
        EvidenceDrift::Call => (
            "/execution_evidence/attempt/tool_invocation/tool_call_id",
            json!("call-2"),
        ),
    };
    *event.pointer_mut(pointer).expect("existing v2 field") = value;
}

fn copy_hub(fixture: &Fixture, index: usize) -> (PathBuf, SqliteHubStore) {
    let directory = fixture.root.path().join("private-state");
    let source = directory.join("hub.sqlite3");
    let database = directory.join(format!("evidence-copy-{index}.sqlite3"));
    Connection::open(&source)
        .expect("source snapshot connection")
        .execute(
            "VACUUM INTO ?1",
            [database.to_str().expect("copy path UTF-8")],
        )
        .expect("consistent isolated Hub copy");
    let copied = SqliteHubStore::open(&database).expect("open isolated copied Hub");
    (database, copied)
}

fn corrupt_stored_event(database: &std::path::Path, drift: EvidenceDrift) {
    let connection = Connection::open(database).expect("raw copied Hub");
    let original: String = connection
        .query_row(
            "SELECT event_json FROM run_events WHERE run_id=?1 AND seq=?2",
            params!["run-1", 6],
            |row| row.get(0),
        )
        .expect("finished event JSON");
    let mut value: Value = serde_json::from_str(&original).expect("valid stored JSON");
    drift_evidence(&mut value, drift);
    let modified = serde_json::to_string(&value).expect("modified stored JSON");
    assert_eq!(
        modified.len(),
        original.len(),
        "preserve journal byte count"
    );
    assert_eq!(
        connection
            .execute(
                "UPDATE run_events SET event_json=?1 WHERE run_id=?2 AND seq=?3",
                params![modified, "run-1", 6],
            )
            .expect("corrupt isolated copied event"),
        1
    );
}
