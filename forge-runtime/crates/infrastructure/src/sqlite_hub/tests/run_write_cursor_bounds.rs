use super::*;
use crate::runtime_domain::{Message, ToolCall};

#[test]
fn valid_append_that_overflows_cursor_rolls_back_the_event_and_journal() {
    let fixture = Fixture::new();
    let first = seed_tool_calls(&fixture);
    let mut candidate = failure_event(&fixture, String::new());
    candidate.seq = 5;
    candidate.kind = RuntimeEventKind::ToolRejected {
        call: first,
        code: "policy".into(),
        message: "x".repeat(1_500_000),
    };
    assert!(serde_json::to_vec(&candidate).unwrap().len() < MAX_RUN_EVENT_JSON_BYTES);
    let connection = fixture.connection();
    let mut cursor: RunJournalCursor =
        serde_json::from_str(&stored_run_json(&connection, &fixture.record.run_id).1).unwrap();
    cursor.append(&candidate).unwrap();
    assert!(serde_json::to_vec(&cursor).unwrap().len() > MAX_RUN_CURSOR_JSON_BYTES);
    let before = state_digest(&connection);
    assert_conflict(
        &fixture.store.append_event(&candidate).unwrap_err(),
        RunEntity::Event,
        "Run cursor exceeds its durable byte limit",
    );
    assert_eq!(state_digest(&connection), before);
    assert_eq!(
        fixture
            .store
            .inspect_run(&fixture.record.run_id)
            .unwrap()
            .events
            .len(),
        4
    );
}

fn seed_tool_calls(fixture: &Fixture) -> ToolCall {
    let first = ToolCall {
        id: "first-call".into(),
        name: "read_file".into(),
        arguments: serde_json::json!({"path": "README.md"}),
    };
    let second = ToolCall {
        id: "remaining-call".into(),
        name: "read_file".into(),
        arguments: serde_json::json!({"path": "x".repeat(1_500_000)}),
    };
    append_kind(fixture, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    append_kind(
        fixture,
        4,
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: String::new(),
                tool_calls: vec![first.clone(), second],
            },
        },
    );
    first
}

fn append_kind(fixture: &Fixture, sequence: u64, kind: RuntimeEventKind) {
    let mut event = failure_event(fixture, String::new());
    event.seq = sequence;
    event.kind = kind;
    fixture.store.append_event(&event).unwrap();
}
