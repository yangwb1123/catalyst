use std::{error::Error, path::Path, sync::Arc};

#[cfg(unix)]
pub(crate) use crate::command_approval::Gate;
pub(crate) use forge_runtime_infrastructure::CapStdAgentWorkspace;
#[cfg(unix)]
pub(crate) use forge_runtime_infrastructure::ExecCommandTool;
use forge_runtime_infrastructure::{CapStdWorkspaceFactory, ReadFileTool};
#[cfg(not(unix))]
pub(crate) struct Gate;
#[cfg(not(unix))]
impl Gate {
    pub(crate) fn new(
        _: &crate::args::Args,
        _: &CapStdAgentWorkspace,
        _: u32,
    ) -> Result<Self, &'static str> {
        Err("command approval requires Unix")
    }
}

use crate::{
    runtime_application::{
        RuntimeError, ToolCatalog, validate_agent_tool_catalog, validate_resume_workspace_identity,
    },
    runtime_domain::{
        CURRENT_AGENT_TOOLSET_VERSION, Capability, LEGACY_AGENT_TOOLSET_VERSION, RunExecution,
        RunProvider, WorkspaceIdentity, WorkspaceReadFactory,
    },
};

pub(crate) fn open(
    required: bool,
    workspace: &Path,
) -> Result<Option<CapStdAgentWorkspace>, RuntimeError> {
    if !required {
        return Ok(None);
    }
    CapStdAgentWorkspace::open(workspace)
        .map(Some)
        .map_err(|error| RuntimeError::Workspace(error.to_string()))
}

pub(crate) fn identity(
    workspace: Option<&CapStdAgentWorkspace>,
) -> Result<&WorkspaceIdentity, RuntimeError> {
    workspace
        .map(CapStdAgentWorkspace::workspace_identity)
        .ok_or_else(missing)
}

pub(crate) fn validate_execution(
    execution: &RunExecution,
    workspace: Option<&CapStdAgentWorkspace>,
) -> Result<(), RuntimeError> {
    #[cfg(not(unix))]
    ensure_dev_supported(matches!(
        &execution.provider,
        RunProvider::OpenAiAgent { dev: true, .. }
            | RunProvider::OpenAiAgentJsonSchema { dev: true, .. }
    ))?;
    validate_resume_workspace_identity(
        execution,
        workspace.map(CapStdAgentWorkspace::workspace_identity),
    )
}

#[cfg(not(unix))]
pub(crate) fn ensure_dev_supported(dev: bool) -> Result<(), RuntimeError> {
    if dev {
        return Err(RuntimeError::Workspace(
            "dev Agent requires Unix descriptor-anchored process execution".into(),
        ));
    }
    Ok(())
}

#[cfg(test)]
pub(crate) fn runtime_tools(
    execution: &RunExecution,
    agent_workspace: Option<&CapStdAgentWorkspace>,
) -> Result<(ToolCatalog, Vec<Capability>), Box<dyn Error>> {
    runtime_tools_with_gate(execution, agent_workspace, None)
}

pub(crate) fn runtime_tools_with_gate(
    execution: &RunExecution,
    agent_workspace: Option<&CapStdAgentWorkspace>,
    gate: Option<Gate>,
) -> Result<(ToolCatalog, Vec<Capability>), Box<dyn Error>> {
    if execution.requires_command_approval() != gate.is_some() {
        return Err("command approval policy unavailable or mismatched".into());
    }
    let mut tools = ToolCatalog::default();
    if let RunProvider::OpenAiAgent {
        dev,
        toolset_version,
        ..
    }
    | RunProvider::OpenAiAgentJsonSchema {
        dev,
        toolset_version,
        ..
    } = &execution.provider
    {
        validate_toolset_version(execution)?;
        let workspace = agent_workspace.ok_or_else(missing)?;
        tools.register(Arc::new(ReadFileTool))?;
        if *toolset_version != LEGACY_AGENT_TOOLSET_VERSION {
            tools.register(Arc::new(workspace.list_files_tool()))?;
            tools.register(Arc::new(workspace.search_text_tool()))?;
        }
        if *dev {
            tools.register(Arc::new(workspace.edit_file_tool()))?;
            #[cfg(unix)]
            if let Some(gate) = gate {
                tools.register(Arc::new(gate.tool(workspace)))?;
            } else {
                tools.register(Arc::new(workspace.exec_command_tool()))?;
            }
            #[cfg(not(unix))]
            tools.register(Arc::new(workspace.exec_command_tool()))?;
        }
        validate_agent_tool_catalog(execution, &tools)?;
        return Ok((tools, execution.allowed_capabilities()));
    }
    if !execution.allowed_read_paths.is_empty() {
        tools.register(Arc::new(ReadFileTool::restricted(
            execution.allowed_read_paths.iter().cloned(),
        )))?;
    }
    Ok((tools, execution.allowed_capabilities()))
}

pub(crate) fn runtime_factory(
    execution: &RunExecution,
    agent_workspace: Option<CapStdAgentWorkspace>,
) -> Result<Arc<dyn WorkspaceReadFactory>, RuntimeError> {
    if execution.is_agent() {
        return agent_workspace
            .map(|workspace| Arc::new(workspace) as Arc<dyn WorkspaceReadFactory>)
            .ok_or_else(missing);
    }
    Ok(Arc::new(CapStdWorkspaceFactory))
}

fn missing() -> RuntimeError {
    RuntimeError::Workspace("Agent execution requires one anchored workspace bundle".into())
}

fn validate_toolset_version(execution: &RunExecution) -> Result<(), RuntimeError> {
    let (toolset_version, supported) = match &execution.provider {
        RunProvider::OpenAiAgent {
            toolset_version, ..
        } => (
            toolset_version,
            [LEGACY_AGENT_TOOLSET_VERSION, CURRENT_AGENT_TOOLSET_VERSION].contains(toolset_version),
        ),
        RunProvider::OpenAiAgentJsonSchema {
            toolset_version,
            response_format,
            ..
        } => (
            toolset_version,
            *toolset_version == CURRENT_AGENT_TOOLSET_VERSION && response_format.validate().is_ok(),
        ),
        _ => return Ok(()),
    };
    if supported || execution.requires_command_approval() {
        return Ok(());
    }
    Err(RuntimeError::Protocol(format!(
        "unsupported persisted Agent toolset version {toolset_version}"
    )))
}
