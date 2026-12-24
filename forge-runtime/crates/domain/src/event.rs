use serde::{Deserialize, Serialize};

use crate::{Message, ProcessExit, RunOutcome, ToolCall, execution::fabric::ExecutionEvidence};

pub const PROTOCOL_VERSION: u16 = 1;

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
pub struct RuntimeEvent {
    pub v: u16,
    pub session_id: String,
    pub run_id: String,
    pub seq: u64,
    pub emitted_at_ms: u64,
    #[serde(flatten)]
    pub kind: RuntimeEventKind,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Serialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum RuntimeEventKind {
    RunStarted {
        prompt: String,
    },
    TurnStarted {
        turn: u32,
    },
    AssistantDelta {
        delta: String,
    },
    MessageCommitted {
        message: Message,
    },
    ToolStarted {
        call: ToolCall,
    },
    ToolFinished {
        call_id: String,
        name: String,
        output: String,
        is_error: bool,
        truncated: bool,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        execution_evidence: Option<ExecutionEvidence>,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        process_exit: Option<ProcessExit>,
    },
    ToolRejected {
        call: ToolCall,
        code: String,
        message: String,
    },
    RuntimeError {
        code: String,
        message: String,
    },
    RunFinished {
        outcome: RunOutcome,
    },
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
pub struct EventSinkError {
    pub message: String,
}

impl EventSinkError {
    #[must_use]
    pub fn new(message: impl Into<String>) -> Self {
        Self {
            message: message.into(),
        }
    }
}

impl std::fmt::Display for EventSinkError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str(&self.message)
    }
}

impl std::error::Error for EventSinkError {}

pub trait EventSink {
    /// Appends one complete event to the sink.
    ///
    /// # Errors
    ///
    /// Returns an error when the sink cannot accept or write the event.
    fn emit(&mut self, event: &RuntimeEvent) -> Result<(), EventSinkError>;
}

#[cfg(test)]
mod tests {
    use super::{PROTOCOL_VERSION, RuntimeEvent, RuntimeEventKind};
    use crate::ProcessExit;

    #[test]
    fn process_exit_wire_rejects_ambiguous_or_impossible_shapes() {
        for invalid in [
            serde_json::json!({"kind": "signaled", "code": 7}),
            serde_json::json!({"kind": "exited"}),
            serde_json::json!({"kind": "exited", "code": "7"}),
            serde_json::json!({"kind": "unknown"}),
        ] {
            assert!(serde_json::from_value::<ProcessExit>(invalid).is_err());
        }
    }

    #[test]
    fn legacy_tool_finished_json_decodes_without_changing_its_shape() {
        let legacy = serde_json::json!({
            "v": PROTOCOL_VERSION,
            "session_id": "session-1",
            "run_id": "run-1",
            "seq": 6,
            "emitted_at_ms": 7,
            "type": "tool_finished",
            "call_id": "call-1",
            "name": "read_file",
            "output": "ok",
            "is_error": false,
            "truncated": false
        });

        let event: RuntimeEvent =
            serde_json::from_value(legacy.clone()).expect("legacy event remains readable");
        assert!(matches!(
            event.kind,
            RuntimeEventKind::ToolFinished {
                execution_evidence: None,
                process_exit: None,
                ..
            }
        ));
        assert_eq!(
            serde_json::to_value(event).expect("event re-encodes"),
            legacy
        );
    }

    #[test]
    fn event_kind_is_flattened_into_envelope() {
        let event = RuntimeEvent {
            v: PROTOCOL_VERSION,
            session_id: "session-1".into(),
            run_id: "run-1".into(),
            seq: 1,
            emitted_at_ms: 0,
            kind: RuntimeEventKind::TurnStarted { turn: 2 },
        };

        let value = serde_json::to_value(event).expect("event serializes");
        assert_eq!(value["type"], "turn_started");
        assert_eq!(value["turn"], 2);
        assert_eq!(value["v"], PROTOCOL_VERSION);
    }
}
use std::{
    future::poll_fn,
    sync::{
        Arc, Mutex, MutexGuard,
        atomic::{AtomicBool, Ordering},
    },
    task::{Poll, Waker},
};

#[derive(Clone, Debug, Default)]
pub struct Cancellation {
    state: Arc<CancellationState>,
}

#[derive(Debug, Default)]
struct CancellationState {
    cancelled: AtomicBool,
    wakers: Mutex<Vec<Waker>>,
}

impl Cancellation {
    pub fn cancel(&self) {
        if self.state.cancelled.swap(true, Ordering::AcqRel) {
            return;
        }
        let wakers = std::mem::take(&mut *self.wakers());
        for waker in wakers {
            waker.wake();
        }
    }

    #[must_use]
    pub fn is_cancelled(&self) -> bool {
        self.state.cancelled.load(Ordering::Acquire)
    }

    pub async fn cancelled(&self) {
        poll_fn(|context| {
            if self.is_cancelled() {
                return Poll::Ready(());
            }
            let mut wakers = self.wakers();
            if self.is_cancelled() {
                return Poll::Ready(());
            }
            if !wakers.iter().any(|waker| waker.will_wake(context.waker())) {
                wakers.push(context.waker().clone());
            }
            Poll::Pending
        })
        .await;
    }

    fn wakers(&self) -> MutexGuard<'_, Vec<Waker>> {
        self.state
            .wakers
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
    }
}
