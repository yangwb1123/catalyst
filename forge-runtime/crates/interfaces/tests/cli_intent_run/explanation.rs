use std::{fs, process::Output};

use forge_runtime_domain::{HubStore, Message, RunStore, RuntimeEvent, RuntimeEventKind, ToolCall};
use rusqlite::{Connection, params};
use serde_json::{Value, json};

use super::{
    Fixture, assert_private_metadata, assert_rejected, json_output, queue_command, resume_offline,
};

#[test]
fn unprepared_and_seed_diagnoses_remain_read_only_after_revocation() {
    let fixture = Fixture::new(60_000);
    assert_diagnosis(&fixture, "unprepared", false);
    fixture.assert_no_run();
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    let store = fixture.store();
    let before = store.inspect_run(run_id).unwrap();
    store
        .revoke_project_execution_consent(&fixture.owner, &fixture.grant_id, "explain-revoke")
        .unwrap();
    let _guard = store.try_acquire_run_execution_guard().unwrap();
    fs::remove_dir_all(&fixture.project).unwrap();
    fs::remove_file(&fixture.profile_path).unwrap();
    let blocker = Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    blocker.execute_batch("BEGIN IMMEDIATE").unwrap();
    assert_diagnosis(&fixture, "seed_only", true);
    blocker.execute_batch("ROLLBACK").unwrap();
    assert_eq!(store.inspect_run(run_id).unwrap(), before);
    assert_eq!(fixture.prompts().len(), 1);
}

#[test]
fn cancellation_diagnosis_preserves_both_preparation_shapes() {
    for prepared in [false, true] {
        let fixture = Fixture::new(60_000);
        if prepared {
            json_output(&fixture.prepare());
        }
        let cancellation = json_output(&queue_command(&fixture, "cancel-intent", &[]));
        let explanation = assert_diagnosis(&fixture, "cancelled", prepared);
        assert_eq!(explanation["intent"]["admission"]["status"], "pending");
        assert_eq!(
            explanation["intent"]["run"]["run_id"],
            cancellation["cancellation"]["run_id"]
        );
        assert_eq!(fixture.prompts().len(), 1);
    }
}

#[test]
fn advanced_and_pending_tool_diagnoses_never_repeat_work() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    append(&fixture, run_id, RuntimeEventKind::TurnStarted { turn: 1 });
    assert_diagnosis(&fixture, "recovery_required", true);
    let call = ToolCall {
        id: "private-call-id".into(),
        name: "read_file".into(),
        arguments: json!({"path":"private-tool-path"}),
    };
    append(
        &fixture,
        run_id,
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: "private-model-text".into(),
                tool_calls: vec![call.clone()],
            },
        },
    );
    append(&fixture, run_id, RuntimeEventKind::ToolStarted { call });
    let before = fixture.store().inspect_run(run_id).unwrap();
    let explanation = assert_diagnosis(&fixture, "pending_tool_effect", true);
    let encoded = serde_json::to_string(&explanation).unwrap();
    for secret in ["private-call-id", "private-tool-path", "private-model-text"] {
        assert!(!encoded.contains(secret));
    }
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
    assert_eq!(fixture.prompts().len(), 1);
}

#[test]
fn terminal_human_and_json_diagnostics_do_not_require_execution_inputs() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    resume_offline(&fixture, run_id);
    let before = fixture.store().inspect_run(run_id).unwrap();
    let prompts = fixture.prompts();
    fs::remove_dir_all(&fixture.project).unwrap();
    fs::remove_file(&fixture.profile_path).unwrap();
    let blocker = Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    blocker.execute_batch("BEGIN IMMEDIATE").unwrap();
    assert_diagnosis(&fixture, "terminal", true);
    let human = explain(&fixture, &fixture.intent_id, false);
    assert!(human.status.success());
    let text = String::from_utf8(human.stdout).unwrap();
    assert!(text.contains("run explain RUN_ID"));
    assert!(text.contains("current consent and worker activity were not checked"));
    assert!(text.contains(run_id));
    assert_private_metadata(&fixture, &Value::String(text));
    blocker.execute_batch("ROLLBACK").unwrap();
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
    assert_eq!(fixture.prompts(), prompts);
}

#[test]
fn corrupt_middle_event_is_rejected_without_disclosing_decoder_content() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    resume_offline(&fixture, run_id);
    let connection = Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    connection.execute(
        "UPDATE run_events SET event_json=json_set(event_json,'$.type',?2) WHERE run_id=?1 AND seq=3",
        params![run_id, "private-invalid-journal-type"],
    ).unwrap();
    json_output(&queue_command(&fixture, "show-intent", &[]));
    let before = fs::read(fixture.state.join("hub.sqlite3")).unwrap();
    let result = explain(&fixture, &fixture.intent_id, true);
    assert_rejected(&result);
    assert!(result.stdout.is_empty());
    let error = String::from_utf8(result.stderr).unwrap();
    assert_eq!(
        error.trim(),
        "local intent explanation failed: corrupt_state"
    );
    assert!(!error.contains("private-invalid-journal-type"));
    assert_eq!(fs::read(fixture.state.join("hub.sqlite3")).unwrap(), before);
}

#[test]
fn foreign_and_missing_intents_share_the_same_hidden_error() {
    let fixture = Fixture::new(60_000);
    let missing = explain(&fixture, "absent-intent", true);
    assert_rejected(&missing);
    let mut foreign = fixture.owner.clone();
    foreign.subject = "foreign-account".into();
    fs::write(&fixture.owner_path, serde_json::to_vec(&foreign).unwrap()).unwrap();
    let hidden = explain(&fixture, &fixture.intent_id, true);
    assert_rejected(&hidden);
    assert_eq!(hidden.stderr, missing.stderr);
    assert!(hidden.stdout.is_empty());
    fixture.assert_no_run();
}

#[test]
fn explanation_never_creates_a_missing_hub_or_migrates_an_old_schema() {
    let fixture = Fixture::new(60_000);
    let database = fixture.state.join("hub.sqlite3");
    let connection = Connection::open(&database).unwrap();
    connection.pragma_update(None, "user_version", 35).unwrap();
    drop(connection);
    let before = fs::read(&database).unwrap();
    assert_rejected(&explain(&fixture, &fixture.intent_id, true));
    assert_eq!(fs::read(&database).unwrap(), before);
    fs::rename(&fixture.state, fixture.root.path().join("original-state")).unwrap();
    assert_rejected(&explain(&fixture, &fixture.intent_id, true));
    assert!(!fixture.state.exists());
}

fn assert_diagnosis(fixture: &Fixture, diagnosis: &str, inspected: bool) -> Value {
    let value = json_output(&explain(fixture, &fixture.intent_id, true));
    assert_eq!(value["v"], 1);
    assert_eq!(value["type"], "local_intent_explanation");
    assert_eq!(value["external_effects"], false);
    assert_eq!(value.as_object().unwrap().len(), 4);
    let explanation = &value["explanation"];
    assert_eq!(explanation.as_object().unwrap().len(), 3);
    assert_eq!(explanation["diagnosis"], diagnosis);
    assert_eq!(explanation["journal_inspected"], inspected);
    assert_eq!(
        explanation["intent"]["admission"]["intent_id"],
        fixture.intent_id
    );
    assert_private_metadata(fixture, &value);
    explanation.clone()
}

fn explain(fixture: &Fixture, intent_id: &str, json: bool) -> Output {
    let mut arguments = vec![
        "-C",
        fixture.project.to_str().unwrap(),
        "run",
        "explain-intent",
        intent_id,
        "--owner",
        fixture.owner_path.to_str().unwrap(),
    ];
    if json {
        arguments.insert(0, "--json");
    }
    fixture.invoke(&arguments)
}

fn append(fixture: &Fixture, run_id: &str, kind: RuntimeEventKind) {
    let store = fixture.store();
    let inspection = store.inspect_run(run_id).unwrap();
    store
        .append_event(&RuntimeEvent {
            v: 1,
            session_id: fixture.conversation_id.clone(),
            run_id: run_id.into(),
            seq: u64::try_from(inspection.events.len()).unwrap() + 1,
            emitted_at_ms: inspection.run.created_at_ms,
            kind,
        })
        .unwrap();
}
