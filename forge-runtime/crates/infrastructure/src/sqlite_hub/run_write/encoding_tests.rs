use std::{cell::Cell, io::Write};

use serde::{Serialize, Serializer, ser::SerializeSeq};

use super::encoding::{EncodingError, LimitedWriter, encode_json};
use super::{encode_cursor, encode_event, encode_execution};
use crate::runtime_domain::{
    MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EVENTS, MAX_RUN_JOURNAL_BYTES, Message, PROTOCOL_VERSION,
    RUN_STORE_VERSION, RunEntity, RunExecution, RunJournalCursor, RunLimits, RunProvider,
    RunRecord, RunStoreError, RuntimeEvent, RuntimeEventKind,
};

struct CountedSequence<'a> {
    visited: &'a Cell<usize>,
    elements: usize,
    fail_at_end: bool,
}

impl Serialize for CountedSequence<'_> {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        let mut sequence = serializer.serialize_seq(Some(self.elements))?;
        for _ in 0..self.elements {
            self.visited.set(self.visited.get() + 1);
            sequence.serialize_element("repeated element")?;
        }
        if self.fail_at_end {
            return Err(serde::ser::Error::custom("intentional serializer failure"));
        }
        sequence.end()
    }
}

#[test]
fn overflow_stops_visiting_the_remaining_input() {
    let visited = Cell::new(0);
    let value = CountedSequence {
        visited: &visited,
        elements: 10_000,
        fail_at_end: false,
    };
    assert!(matches!(
        encode_json(&value, 8),
        Err(EncodingError::LimitExceeded)
    ));
    assert!(visited.get() > 0);
    assert!(
        visited.get() < value.elements,
        "visited the entire oversized input"
    );
}

#[test]
fn overflow_precedes_a_serializer_failure_in_the_unvisited_tail() {
    let visited = Cell::new(0);
    let value = CountedSequence {
        visited: &visited,
        elements: 100,
        fail_at_end: true,
    };
    assert!(matches!(
        encode_json(&value, 8),
        Err(EncodingError::LimitExceeded)
    ));
    assert!(visited.get() < value.elements);
}

#[test]
fn serializer_failure_before_overflow_keeps_the_original_failure() {
    let visited = Cell::new(0);
    let value = CountedSequence {
        visited: &visited,
        elements: 1,
        fail_at_end: true,
    };
    assert!(matches!(encode_json(&value, 128),
        Err(EncodingError::Serialization(message))
        if message == "intentional serializer failure"));
    assert_eq!(visited.get(), 1);
}

#[test]
fn exact_encoded_byte_limits_include_quotes_escaping_and_utf8() {
    for value in ["", "plain", "é雪🙂", "\"\\\n\r\t\0", "é\n雪\"🙂"] {
        let canonical = serde_json::to_string(value).unwrap();
        assert_eq!(encode_json(value, canonical.len()).unwrap(), canonical);
        assert!(
            matches!(
                encode_json(value, canonical.len() - 1),
                Err(EncodingError::LimitExceeded)
            ),
            "{value:?}"
        );
    }
    assert!(matches!(
        encode_json(&(), 0),
        Err(EncodingError::LimitExceeded)
    ));
    assert_eq!(encode_json(&(), 4).unwrap(), "null");
}

#[test]
fn successful_nested_encoding_preserves_existing_json_bytes() {
    let value = serde_json::json!({
        "text": "雪\n\"quoted\"",
        "array": [null, true, 0, -19, 1.25, {"nested": "🙂"}],
        "empty": []
    });
    let canonical = serde_json::to_string(&value).unwrap();
    assert_eq!(encode_json(&value, canonical.len()).unwrap(), canonical);
}

#[test]
fn writer_accepts_zero_and_exact_limits_without_retaining_overflow() {
    let mut empty = LimitedWriter::new(0);
    assert_eq!(empty.write(&[]).unwrap(), 0);
    assert!(empty.write(b"x").is_err());
    assert_eq!(empty.len(), 0);
    let mut exact = LimitedWriter::new(4);
    assert_eq!(exact.write(b"ab").unwrap(), 2);
    assert_eq!(exact.write(b"cd").unwrap(), 2);
    assert_eq!(exact.len(), 4);
    assert!(exact.write(b"e").is_err());
    assert_eq!(exact.len(), 4);
    exact.flush().unwrap();
}

#[test]
fn writer_rejects_crossing_chunks_and_keeps_overflow_sticky() {
    let mut writer = LimitedWriter::new(4);
    writer.write_all(b"a").unwrap();
    assert!(writer.write(b"bcde").is_err());
    assert_eq!(writer.len(), 1);
    assert!(writer.write(b"b").is_err());
    assert!(writer.write(&[]).is_err());
    assert_eq!(writer.len(), 1);
    let mut oversized = LimitedWriter::new(4);
    assert!(oversized.write(&[b'x'; 1_024]).is_err());
    assert_eq!(oversized.len(), 0);
}

#[test]
fn candidate_capacity_preserves_event_then_count_then_aggregate_precedence() {
    let cases = [
        (
            MAX_RUN_EVENTS,
            MAX_RUN_JOURNAL_BYTES,
            MAX_RUN_EVENT_JSON_BYTES + 1,
            "Run event exceeds the durable JSON byte limit",
        ),
        (
            MAX_RUN_EVENTS,
            MAX_RUN_JOURNAL_BYTES,
            1,
            "Run event count exceeds the durable limit",
        ),
        (
            0,
            MAX_RUN_JOURNAL_BYTES,
            1,
            "Run journal exceeds the durable byte limit",
        ),
    ];
    for (events, bytes, candidate, expected) in cases {
        assert_eq!(
            super::validate_candidate_capacity(events, bytes, candidate),
            Err(RunStoreError::Conflict {
                entity: RunEntity::Event,
                message: expected.into()
            })
        );
    }
    assert_eq!(
        super::validate_candidate_capacity(
            MAX_RUN_EVENTS - 1,
            MAX_RUN_JOURNAL_BYTES - MAX_RUN_EVENT_JSON_BYTES,
            MAX_RUN_EVENT_JSON_BYTES
        ),
        Ok(())
    );
}

#[test]
fn production_encoders_preserve_execution_event_and_cursor_json_bytes() {
    let record = example_record();
    assert_eq!(
        encode_execution(&record.execution).unwrap(),
        serde_json::to_string(&record.execution).unwrap()
    );
    let mut cursor = RunJournalCursor::new(&record).unwrap();
    assert_eq!(
        encode_cursor(&cursor).unwrap(),
        serde_json::to_string(&cursor).unwrap()
    );
    for (index, kind) in seed_kinds().into_iter().enumerate() {
        let event = RuntimeEvent {
            v: PROTOCOL_VERSION,
            session_id: record.conversation_id.clone(),
            run_id: record.run_id.clone(),
            seq: u64::try_from(index).unwrap() + 1,
            emitted_at_ms: record.created_at_ms,
            kind,
        };
        assert_eq!(
            encode_event(&event).unwrap(),
            serde_json::to_string(&event).unwrap()
        );
        cursor.append(&event).unwrap();
        assert_eq!(
            encode_cursor(&cursor).unwrap(),
            serde_json::to_string(&cursor).unwrap()
        );
    }
}

fn seed_kinds() -> [RuntimeEventKind; 2] {
    [
        RuntimeEventKind::RunStarted {
            prompt: "read \"雪🙂\"\n".into(),
        },
        RuntimeEventKind::MessageCommitted {
            message: Message::User {
                text: "read \"雪🙂\"\n".into(),
            },
        },
    ]
}

fn example_record() -> RunRecord {
    RunRecord {
        v: RUN_STORE_VERSION,
        run_id: "run-雪🙂".into(),
        conversation_id: "conversation".into(),
        prompt_id: "prompt".into(),
        project_id: "project".into(),
        execution: RunExecution {
            provider: RunProvider::DeterministicRead {
                path: "README.md".into(),
            },
            system_prompt: "Read \"雪🙂\"\n".into(),
            allowed_read_paths: vec!["README.md".into()],
            limits: RunLimits::default(),
        },
        protocol_version: PROTOCOL_VERSION,
        created_at_ms: 1,
    }
}
