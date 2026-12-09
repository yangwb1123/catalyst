use std::path::{Component, Path};

use crate::{
    CURRENT_AGENT_TOOLSET_VERSION, MAX_HUB_ENTITY_ID_BYTES, RunExecution, RunLimits, RunProvider,
    RunStoreError,
};

use super::invalid;

pub(super) fn identifier(value: &str) -> bool {
    !value.is_empty()
        && value.len() <= MAX_HUB_ENTITY_ID_BYTES
        && value.trim() == value
        && !value.chars().any(char::is_control)
}

pub(super) fn execution(value: &RunExecution) -> Result<(), RunStoreError> {
    if value.system_prompt.trim().is_empty()
        || value.system_prompt.contains('\0')
        || !limits_valid(&value.limits)
    {
        return Err(invalid(
            "local intent execution prompt or limits are invalid",
        ));
    }
    match &value.provider {
        RunProvider::DeterministicRead { path } => {
            if !relative_path(path)
                || value.allowed_read_paths.len() != 1
                || value.allowed_read_paths.first() != Some(path)
            {
                return Err(invalid(
                    "deterministic intent requires exactly its declared read path",
                ));
            }
        }
        RunProvider::OpenAiAgent {
            endpoint,
            model,
            toolset_version,
            workspace_identity,
            ..
        } => {
            if !endpoint_valid(endpoint)
                || !identifier(model)
                || *toolset_version != CURRENT_AGENT_TOOLSET_VERSION
                || workspace_identity.is_none()
                || !value.allowed_read_paths.is_empty()
            {
                return Err(invalid("local intent Agent execution binding is invalid"));
            }
        }
        RunProvider::OpenAiResponses { .. } | RunProvider::OpenAiAgentJsonSchema { .. } => {
            return Err(invalid(
                "local intent profile requires a supported local Run provider",
            ));
        }
    }
    Ok(())
}

fn limits_valid(limits: &RunLimits) -> bool {
    (1..=64).contains(&limits.max_turns)
        && limits.max_tool_calls <= 256
        && (1..=128 * 1024).contains(&limits.max_tool_output_bytes)
        && (1..=256 * 1024).contains(&limits.max_model_output_bytes)
        && (1..=4_096).contains(&limits.max_model_events)
        && (1..=32_768).contains(&limits.max_output_tokens_per_turn)
        && u64::from(limits.max_tool_calls) * limits.max_tool_output_bytes as u64 * 12
            <= 32 * 1024 * 1024
}

fn relative_path(value: &str) -> bool {
    !value.is_empty()
        && value.len() <= 4_096
        && !value.chars().any(char::is_control)
        && !value.contains('\\')
        && !value.starts_with('/')
        && value
            .split('/')
            .all(|part| !matches!(part, "" | "." | ".."))
        && Path::new(value)
            .components()
            .all(|part| matches!(part, Component::Normal(_)))
}

fn endpoint_valid(value: &str) -> bool {
    if value.len() > 2_048 || value.trim() != value || value.chars().any(char::is_control) {
        return false;
    }
    let Ok(url) = url::Url::parse(value) else {
        return false;
    };
    let transport_valid = match url.scheme() {
        "https" => url.port().is_none(),
        "http" => url.host_str().is_some_and(loopback_host),
        _ => false,
    };
    transport_valid
        && url.host_str().is_some()
        && url.username().is_empty()
        && url.password().is_none()
        && url.query().is_none()
        && url.fragment().is_none()
        && matches!(url.path(), "/v1" | "/v1/")
}

fn loopback_host(value: &str) -> bool {
    value == "localhost"
        || value
            .trim_start_matches('[')
            .trim_end_matches(']')
            .parse::<std::net::IpAddr>()
            .is_ok_and(|address| address.is_loopback())
}
