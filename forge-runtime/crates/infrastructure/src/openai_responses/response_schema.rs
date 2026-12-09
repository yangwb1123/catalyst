use serde_json::{Value, json};

use crate::runtime_domain::{
    AgentResponseSchema, AgentResponseSchemaConfig, ModelRequest, ProviderError,
};

use super::{OpenAiResponsesProvider, config_error, provider_protocol_error, request};

impl OpenAiResponsesProvider {
    /// Opts this provider into the validated Agent response schema profile.
    ///
    /// Every prepared request is bound to the exact configured `text.format`.
    /// This requests structured output but does not certify that the endpoint
    /// supports it or that its final answer conforms. The Agent application
    /// validates final answers; tool-use turns retain their existing semantics.
    /// No fallback format or automatic retry is introduced.
    ///
    /// # Errors
    ///
    /// Returns a fixed configuration error when the profile is invalid.
    pub fn with_response_schema(
        mut self,
        config: &AgentResponseSchemaConfig,
    ) -> Result<Self, ProviderError> {
        self.response_schema = Some(
            config
                .validate()
                .map_err(|_| config_error("agent response schema configuration is invalid"))?,
        );
        Ok(self)
    }
}

pub(super) fn encode_request_bytes(
    model: &str,
    model_request: &ModelRequest,
    schema: &AgentResponseSchema,
) -> Result<Vec<u8>, ProviderError> {
    let mut value = request::encode_request(model, model_request)?;
    value["text"] = configured_text(schema);
    request::canonical_json_bytes(value)
}

pub(super) fn validate_request_bytes(
    schema: &AgentResponseSchema,
    bytes: &[u8],
) -> Result<(), ProviderError> {
    let value = serde_json::from_slice::<Value>(bytes).map_err(|_| schema_mismatch())?;
    if value.get("text") != Some(&configured_text(schema)) {
        return Err(schema_mismatch());
    }
    Ok(())
}

fn configured_text(schema: &AgentResponseSchema) -> Value {
    json!({
        "format": {
            "type": "json_schema",
            "name": "forge_agent_result",
            "strict": true,
            "schema": schema.schema(),
        }
    })
}

fn schema_mismatch() -> ProviderError {
    provider_protocol_error(
        "prepared request response schema does not match the configured profile",
    )
}
