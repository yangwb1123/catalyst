use std::io::{self, Write};

use crate::runtime_domain::{
    MAX_RUN_CURSOR_JSON_BYTES, MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EXECUTION_JSON_BYTES, RunEntity,
    RunExecution, RunJournalCursor, RunStoreError, RuntimeEvent,
};

use super::conflict;

#[derive(Debug)]
pub(super) enum EncodingError {
    LimitExceeded,
    Serialization(String),
}

pub(super) fn encode_json<T: serde::Serialize + ?Sized>(
    value: &T,
    max_bytes: usize,
) -> Result<String, EncodingError> {
    let mut writer = LimitedWriter::new(max_bytes);
    let result = serde_json::to_writer(&mut writer, value);
    if writer.overflowed {
        return Err(EncodingError::LimitExceeded);
    }
    result.map_err(|error| EncodingError::Serialization(error.to_string()))?;
    String::from_utf8(writer.bytes).map_err(|error| EncodingError::Serialization(error.to_string()))
}

pub(super) struct LimitedWriter {
    bytes: Vec<u8>,
    limit: usize,
    overflowed: bool,
}

impl LimitedWriter {
    pub(super) fn new(limit: usize) -> Self {
        Self {
            bytes: Vec::new(),
            limit,
            overflowed: false,
        }
    }

    #[cfg(test)]
    pub(super) fn len(&self) -> usize {
        self.bytes.len()
    }
}

impl Write for LimitedWriter {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        // Reject the entire chunk; only logical content length is capped.
        // Source values, serializer work and Vec allocation capacity are separate.
        if self.overflowed || bytes.len() > self.limit.saturating_sub(self.bytes.len()) {
            self.overflowed = true;
            return Err(io::Error::other("Run JSON byte limit exceeded"));
        }
        self.bytes.extend_from_slice(bytes);
        Ok(bytes.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

pub(super) fn encode_execution(execution: &RunExecution) -> Result<String, RunStoreError> {
    encode_json(execution, MAX_RUN_EXECUTION_JSON_BYTES).map_err(|error| match error {
        EncodingError::LimitExceeded => conflict(
            RunEntity::Run,
            "execution configuration exceeds its durable byte limit",
        ),
        EncodingError::Serialization(message) => conflict(
            RunEntity::Run,
            &format!("execution cannot encode: {message}"),
        ),
    })
}

pub(super) fn encode_cursor(cursor: &RunJournalCursor) -> Result<String, RunStoreError> {
    encode_json(cursor, MAX_RUN_CURSOR_JSON_BYTES).map_err(|error| match error {
        EncodingError::LimitExceeded => conflict(
            RunEntity::Event,
            "Run cursor exceeds its durable byte limit",
        ),
        EncodingError::Serialization(message) => conflict(
            RunEntity::Run,
            &format!("Run cursor cannot encode: {message}"),
        ),
    })
}

pub(super) fn encode_event(event: &RuntimeEvent) -> Result<String, RunStoreError> {
    encode_json(event, MAX_RUN_EVENT_JSON_BYTES).map_err(|error| match error {
        EncodingError::LimitExceeded => conflict(
            RunEntity::Event,
            "Run event exceeds the durable JSON byte limit",
        ),
        EncodingError::Serialization(message) => conflict(
            RunEntity::Event,
            &format!("event cannot be serialized: {message}"),
        ),
    })
}
