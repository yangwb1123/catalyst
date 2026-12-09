#![cfg(unix)]

#[path = "cli_agent_e2e_support/mod.rs"]
#[allow(dead_code)]
mod e2e_support;
#[path = "cli_agent_lookup_support/mod.rs"]
#[allow(dead_code)]
mod lookup;

use std::{fs, process::Output};

use lookup::Fixture;
use rusqlite::Connection;
use serde_json::{Value, json};

#[test]
fn keyed_replay_hides_private_provider_discriminator_in_both_output_modes() {
    assert_private_replay(
        "UPDATE runs SET execution_json=json_set(execution_json,'$.provider.kind',?1)",
        "private-provider-kind-\u{1b}[31m\nmarker",
    );
}

#[test]
fn keyed_replay_hides_private_dev_value_in_both_output_modes() {
    assert_private_replay(
        "UPDATE runs SET execution_json=json_set(execution_json,'$.provider.dev',?1)",
        "private-dev-value-\u{202e}\nmarker",
    );
}

#[test]
fn keyed_replay_hides_private_limit_value_in_both_output_modes() {
    assert_private_replay(
        "UPDATE runs SET execution_json=json_set(execution_json,'$.limits.max_turns',?1)",
        "private-limit-value-\u{1b}[2J\nmarker",
    );
}

#[test]
fn keyed_replay_hides_private_journal_discriminator_in_both_output_modes() {
    assert_private_replay(
        "UPDATE run_events SET event_json=json_set(event_json,'$.type',?1) WHERE seq=1",
        "private-journal-kind-\u{202e}\nmarker",
    );
}

#[test]
fn keyed_replay_hides_private_hub_scope_in_both_output_modes() {
    assert_private_replay(
        "UPDATE conversations SET scope_kind=?1 WHERE id=(SELECT conversation_id FROM runs)",
        "private-hub-scope-\u{1b}[31m\nmarker",
    );
}

fn assert_private_replay(sql: &str, canary: &str) {
    // The only model call is the completed fixture's loopback response. Neither
    // corrupted replay may contact even that offline provider or mutate state.
    let fixture = Fixture::completed();
    let database = fixture.state.join("hub.sqlite3");
    let connection = Connection::open(&database).unwrap();
    connection
        .pragma_update(None, "ignore_check_constraints", true)
        .unwrap();
    assert_eq!(connection.execute(sql, [canary]).unwrap(), 1);
    drop(connection);
    let before = fixture.snapshot();
    let bytes_before = fs::read(&database).unwrap();
    for json in [false, true] {
        let output = if json {
            fixture.invoke_json()
        } else {
            fixture.invoke(None)
        };
        assert_hidden_failure(&output, canary, json);
        assert_eq!(fixture.snapshot(), before);
        assert_eq!(fs::read(&database).unwrap(), bytes_before);
    }
    fixture.assert_run_counts(1, 2);
    fixture.finish(1);
}

fn assert_hidden_failure(output: &Output, canary: &str, json: bool) {
    assert_eq!(output.status.code(), Some(1));
    assert!(
        output.stdout.is_empty(),
        "setup failure emitted success data"
    );
    let error = String::from_utf8(output.stderr.clone()).unwrap();
    let marker = canary.split('-').take(3).collect::<Vec<_>>().join("-");
    assert!(
        !error.contains(&marker),
        "stored content disclosed: {error:?}"
    );
    assert!(!error.contains('\u{1b}') && !error.contains('\u{202e}'));
    if json {
        assert_eq!(
            serde_json::from_str::<Value>(&error).unwrap(),
            json!({"type": "agent_failed", "code": "corrupt_state"})
        );
    } else {
        assert_eq!(
            error,
            "Agent failed: agent setup failed (corrupt_state): store data is corrupt; inspect the local Hub state before retrying\n"
        );
    }
}
