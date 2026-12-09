mod json;
mod shape;

use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::fmt;

pub const AGENT_RESPONSE_SCHEMA_PROFILE_VERSION: u16 = 1;
pub const MAX_AGENT_RESPONSE_SCHEMA_BYTES: usize = 16 * 1024;
pub const MAX_AGENT_RESPONSE_ANSWER_BYTES: usize = 64 * 1024;
pub const MAX_AGENT_RESPONSE_SCHEMA_DEPTH: usize = 8;
pub const MAX_AGENT_RESPONSE_SCHEMA_NODES: usize = 128;
pub const MAX_AGENT_RESPONSE_OBJECT_FIELDS: usize = 64;
pub const MAX_AGENT_RESPONSE_ARRAY_ITEMS: usize = 256;

/// Persisted declaration; callers must validate it before provider execution.
#[derive(Clone, Debug, Eq, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct AgentResponseSchemaConfig {
    pub profile_version: u16,
    pub schema_json: String,
}

/// One compiled schema within the closed Agent response profile.
#[derive(Clone, Debug)]
pub struct AgentResponseSchema {
    schema: Value,
    shape: shape::SchemaNode,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum AgentResponseSchemaError {
    InvalidSchema,
    InvalidAnswer,
}

impl fmt::Display for AgentResponseSchemaError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(match self {
            Self::InvalidSchema => "invalid_agent_response_schema",
            Self::InvalidAnswer => "invalid_agent_response_schema_answer",
        })
    }
}

impl std::error::Error for AgentResponseSchemaError {}

impl AgentResponseSchemaConfig {
    /// Validates a caller-supplied schema and stores compact sorted-key JSON.
    ///
    /// # Errors
    ///
    /// Rejects malformed, duplicate-key, oversized or unsupported schemas.
    pub fn from_schema_bytes(bytes: &[u8]) -> Result<Self, AgentResponseSchemaError> {
        let validated = AgentResponseSchema::from_bytes(bytes)?;
        Ok(Self {
            profile_version: AGENT_RESPONSE_SCHEMA_PROFILE_VERSION,
            schema_json: canonical(&validated.schema)?,
        })
    }

    /// Revalidates a persisted declaration, including exact canonical bytes.
    ///
    /// # Errors
    ///
    /// Rejects unknown versions, noncanonical JSON and unsupported schemas.
    pub fn validate(&self) -> Result<AgentResponseSchema, AgentResponseSchemaError> {
        if self.profile_version != AGENT_RESPONSE_SCHEMA_PROFILE_VERSION {
            return Err(AgentResponseSchemaError::InvalidSchema);
        }
        let validated = AgentResponseSchema::from_bytes(self.schema_json.as_bytes())?;
        if canonical(&validated.schema)? != self.schema_json {
            return Err(AgentResponseSchemaError::InvalidSchema);
        }
        Ok(validated)
    }
}

impl AgentResponseSchema {
    fn from_bytes(bytes: &[u8]) -> Result<Self, AgentResponseSchemaError> {
        let schema = json::decode(bytes, json::Limits::SCHEMA)
            .map_err(|()| AgentResponseSchemaError::InvalidSchema)?;
        let shape =
            shape::compile(&schema).map_err(|()| AgentResponseSchemaError::InvalidSchema)?;
        Ok(Self {
            schema: sort_json(schema),
            shape,
        })
    }

    #[must_use]
    pub const fn schema(&self) -> &Value {
        &self.schema
    }

    /// Validates the original final-answer text without rewriting it.
    ///
    /// # Errors
    ///
    /// Rejects non-JSON text, duplicate keys, budgets and schema mismatches.
    pub fn validate_answer(&self, answer: &str) -> Result<(), AgentResponseSchemaError> {
        let value = json::decode(answer.as_bytes(), json::Limits::ANSWER)
            .map_err(|()| AgentResponseSchemaError::InvalidAnswer)?;
        if !self.shape.accepts(&value) {
            return Err(AgentResponseSchemaError::InvalidAnswer);
        }
        Ok(())
    }
}

fn canonical(value: &Value) -> Result<String, AgentResponseSchemaError> {
    let encoded =
        serde_json::to_string(value).map_err(|_| AgentResponseSchemaError::InvalidSchema)?;
    if encoded.len() > MAX_AGENT_RESPONSE_SCHEMA_BYTES {
        return Err(AgentResponseSchemaError::InvalidSchema);
    }
    Ok(encoded)
}

fn sort_json(value: Value) -> Value {
    match value {
        Value::Array(items) => Value::Array(items.into_iter().map(sort_json).collect()),
        Value::Object(items) => {
            let sorted = items
                .into_iter()
                .map(|(key, value)| (key, sort_json(value)))
                .collect::<std::collections::BTreeMap<_, _>>();
            Value::Object(sorted.into_iter().collect())
        }
        other => other,
    }
}

#[cfg(test)]
mod boundaries;
#[cfg(test)]
mod provider_tests;
#[cfg(test)]
mod tests;
