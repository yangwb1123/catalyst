use std::{error::Error, fmt, path::Path};

use crate::{
    runtime_application::AgentRuntime,
    runtime_domain::{AgentResponseSchemaConfig, RunExecution, RunProvider},
};

#[cfg(unix)]
use crate::runtime_domain::MAX_AGENT_RESPONSE_SCHEMA_BYTES as MAX_SCHEMA_BYTES;

#[derive(Debug)]
pub(crate) enum SchemaSelectionError {
    Invalid,
    #[cfg(not(unix))]
    Unsupported,
}

impl SchemaSelectionError {
    pub(crate) const fn code(&self) -> &'static str {
        match self {
            Self::Invalid => "response_schema_invalid",
            #[cfg(not(unix))]
            Self::Unsupported => "response_schema_unsupported",
        }
    }
}

impl fmt::Display for SchemaSelectionError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Invalid => formatter.write_str("agent response schema is unavailable or invalid"),
            #[cfg(not(unix))]
            Self::Unsupported => {
                formatter.write_str("agent response schema requires Unix descriptor access")
            }
        }
    }
}

impl Error for SchemaSelectionError {}

pub(crate) fn load(
    selected: Option<&str>,
    workspace: &Path,
) -> Result<Option<AgentResponseSchemaConfig>, Box<dyn Error>> {
    let Some(selected) = selected else {
        return Ok(None);
    };
    let path = workspace.join(selected);
    let bytes = read_schema(&path)?;
    let config = AgentResponseSchemaConfig::from_schema_bytes(&bytes)
        .map_err(|_| SchemaSelectionError::Invalid)?;
    Ok(Some(config))
}

#[cfg(unix)]
fn read_schema(path: &Path) -> Result<Vec<u8>, SchemaSelectionError> {
    use std::{fs::OpenOptions, io::Read, os::unix::fs::OpenOptionsExt};

    let file = OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)
        .map_err(|_| SchemaSelectionError::Invalid)?;
    let metadata = file.metadata().map_err(|_| SchemaSelectionError::Invalid)?;
    if !metadata.is_file() || metadata.len() > MAX_SCHEMA_BYTES as u64 {
        return Err(SchemaSelectionError::Invalid);
    }
    let mut bytes = Vec::new();
    file.take((MAX_SCHEMA_BYTES + 1) as u64)
        .read_to_end(&mut bytes)
        .map_err(|_| SchemaSelectionError::Invalid)?;
    if bytes.len() > MAX_SCHEMA_BYTES {
        return Err(SchemaSelectionError::Invalid);
    }
    Ok(bytes)
}

#[cfg(not(unix))]
fn read_schema(_path: &Path) -> Result<Vec<u8>, SchemaSelectionError> {
    Err(SchemaSelectionError::Unsupported)
}

pub(crate) fn configure_runtime(
    runtime: AgentRuntime,
    execution: &RunExecution,
) -> Result<AgentRuntime, Box<dyn Error>> {
    if let RunProvider::OpenAiAgentJsonSchema {
        response_format, ..
    } = &execution.provider
    {
        let schema = response_format
            .validate()
            .map_err(|_| SchemaSelectionError::Invalid)?;
        return Ok(runtime.with_response_schema(schema));
    }
    Ok(runtime)
}
