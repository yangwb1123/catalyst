use std::{fs, process::Output};

use forge_runtime_domain::ConversationPrompt;
use rusqlite::{Connection, params};

use super::{Fixture, assert_private_metadata, json_output, resume_offline};

const PRIVATE_JOURNAL: &str = "private-journal-type-\u{1b}[31m\nmarker";
const PRIVATE_OWNER: &str = "private-owner-field-\u{1b}[31m\nmarker";
const PRIVATE_PROFILE: &str = "private-profile-field-\u{1b}[31m\nmarker";

#[test]
fn prepare_replay_hides_corrupt_journal_content_in_both_output_modes() {
    assert_journal_failure("prepare-intent", false);
}

#[test]
fn execute_replay_hides_corrupt_journal_content_in_both_output_modes() {
    assert_journal_failure("execute-intent", false);
}

#[test]
fn explanation_hides_corrupt_journal_content_in_both_output_modes() {
    assert_journal_failure("explain-intent", false);
}

#[test]
fn queue_commands_hide_corrupt_latest_event_in_both_output_modes() {
    for operation in ["list-intents", "show-intent", "cancel-intent"] {
        assert_journal_failure(operation, true);
    }
}

fn assert_journal_failure(operation: &str, latest: bool) {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    resume_offline(&fixture, run_id);
    let connection = Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    let sequence: i64 = if latest {
        connection
            .query_row(
                "SELECT max(seq) FROM run_events WHERE run_id=?1",
                [run_id],
                |row| row.get(0),
            )
            .unwrap()
    } else {
        3
    };
    connection
        .execute(
            "UPDATE run_events SET event_json=json_set(event_json,'$.type',?2)
             WHERE run_id=?1 AND seq=?3",
            params![run_id, PRIVATE_JOURNAL, sequence],
        )
        .unwrap();
    drop(connection);
    let before = durable_state(&fixture);
    assert!(before.journal.len() > 3);
    assert_eq!(before.prompts.len(), 2);
    for json in [false, true] {
        let result = invoke(&fixture, operation, json);
        assert_hidden_failure(&fixture, operation, &result, "corrupt_state");
        assert_eq!(durable_state(&fixture), before);
    }
}

#[test]
fn malformed_owner_fields_are_hidden_for_every_owner_command_and_output_mode() {
    let fixture = Fixture::new(60_000);
    let bytes = with_unknown_field(serde_json::to_vec(&fixture.owner).unwrap(), PRIVATE_OWNER);
    fs::write(&fixture.owner_path, bytes).unwrap();
    let before = durable_state(&fixture);
    for operation in [
        "list-intents",
        "show-intent",
        "explain-intent",
        "cancel-intent",
        "prepare-intent",
        "execute-intent",
    ] {
        for json in [false, true] {
            let result = invoke(&fixture, operation, json);
            assert_hidden_failure(&fixture, operation, &result, "input_or_store_unavailable");
            assert_eq!(durable_state(&fixture), before);
            fixture.assert_no_run();
        }
    }
}

#[test]
fn malformed_profile_fields_are_hidden_for_every_profile_command_and_output_mode() {
    let fixture = Fixture::new(60_000);
    let bytes = with_unknown_field(fixture.profile.to_bytes().unwrap(), PRIVATE_PROFILE);
    fs::write(&fixture.profile_path, bytes).unwrap();
    let before = durable_state(&fixture);
    for operation in ["intent-profile", "prepare-intent", "execute-intent"] {
        for json in [false, true] {
            let result = invoke(&fixture, operation, json);
            assert_hidden_failure(&fixture, operation, &result, "conflict");
            assert_eq!(durable_state(&fixture), before);
            fixture.assert_no_run();
        }
    }
}

// Preserve the original compact field order so rejection is due to the unknown
// field rather than whitespace or a reordered profile encoding.
fn with_unknown_field(mut bytes: Vec<u8>, field: &str) -> Vec<u8> {
    assert_eq!(bytes.pop(), Some(b'}'));
    bytes.push(b',');
    bytes.extend(serde_json::to_vec(field).unwrap());
    bytes.extend_from_slice(b":null}");
    bytes
}

fn invoke(fixture: &Fixture, operation: &str, json: bool) -> Output {
    let mut arguments = vec!["run", operation];
    if operation == "intent-profile" {
        arguments.push(fixture.profile_path.to_str().unwrap());
    } else {
        arguments.splice(0..0, ["-C", fixture.project.to_str().unwrap()]);
        if operation != "list-intents" {
            arguments.push(&fixture.intent_id);
        }
        arguments.extend(["--owner", fixture.owner_path.to_str().unwrap()]);
        if matches!(operation, "prepare-intent" | "execute-intent") {
            arguments.extend(["--profile", fixture.profile_path.to_str().unwrap()]);
        }
    }
    if json {
        arguments.insert(0, "--json");
    }
    fixture.invoke(&arguments)
}

fn assert_hidden_failure(fixture: &Fixture, operation: &str, output: &Output, category: &str) {
    assert_eq!(output.status.code(), Some(1), "{operation}");
    assert!(output.stdout.is_empty(), "{operation} emitted success data");
    let error = String::from_utf8(output.stderr.clone()).unwrap();
    let prefix = match operation {
        "execute-intent" => "intent execution failed",
        "explain-intent" => "local intent explanation failed",
        _ => "local intent operation failed",
    };
    assert_eq!(error, format!("{prefix}: {category}\n"), "{operation}");
    for private in [
        "private-journal-type",
        "private-owner-field",
        "private-profile-field",
    ] {
        assert!(!error.contains(private), "{operation} disclosed input");
    }
    assert!(!error.trim_end_matches('\n').chars().any(char::is_control));
    assert_private_metadata(fixture, &serde_json::Value::String(error));
}

#[derive(Debug, Eq, PartialEq)]
struct DurableState {
    database: Vec<u8>,
    journal: Vec<(String, i64, String)>,
    prompts: Vec<ConversationPrompt>,
}

fn durable_state(fixture: &Fixture) -> DurableState {
    let prompts = fixture.prompts();
    let connection = Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    let mut statement = connection
        .prepare("SELECT run_id,seq,event_json FROM run_events ORDER BY run_id,seq")
        .unwrap();
    let journal = statement
        .query_map([], |row| Ok((row.get(0)?, row.get(1)?, row.get(2)?)))
        .unwrap()
        .collect::<Result<Vec<_>, _>>()
        .unwrap();
    DurableState {
        database: fs::read(fixture.state.join("hub.sqlite3")).unwrap(),
        journal,
        prompts,
    }
}
