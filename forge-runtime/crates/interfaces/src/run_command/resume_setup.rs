use std::{error::Error, path::PathBuf, sync::Arc};

use super::{
    AgentRuntime, Args, ConversationHistoryBridge, MAX_HISTORY_CONTENT_BYTES, PreparedResume,
    ResumeAction, ResumePreparation, RunExecutionGuard, RunInspection, RunOutcome,
    RunRecoveryState, RunRequest, RunService, SqliteHubStore, agent_workspace, canonical_project,
    hub_database_path, persisted_resume_prompt, run_provider, validate_project_binding,
};
use crate::runtime_domain::{Capability, RunExecution, RunExecutionCheck, WorkspaceReadFactory};
use forge_runtime_infrastructure::CapStdAgentWorkspace;

pub(super) fn prepare(args: &Args, run_id: &str) -> Result<ResumePreparation, Box<dyn Error>> {
    // A generic resume also reconciles completed answers. Neither operation
    // may skip the controller's execution profile and local ownership checks.
    if crate::local_runtime::is_task_id(run_id) {
        return Err(
            "Control tasks require runtime resume with --after-sequence and --confirm".into(),
        );
    }
    let selected = args
        .project
        .as_deref()
        .ok_or("run resume requires a Project")?;
    let workspace = canonical_project(selected)?;
    let database = hub_database_path(args.state_dir.as_deref())?;
    let store = Arc::new(SqliteHubStore::open(database)?);
    let execution_guard = store.try_acquire_run_execution_guard()?;
    let service = RunService::new(store.clone());
    let inspection = service.inspect_run(run_id)?;
    let gate = if inspection.run.execution.requires_command_approval() {
        Some(agent_workspace::Gate::new(
            args,
            &CapStdAgentWorkspace::open(&workspace)?,
            300_000,
        )?)
    } else {
        None
    };
    from_inspection_with_anchor(
        store,
        execution_guard,
        workspace,
        inspection,
        None,
        None,
        gate,
    )
}

pub(super) fn from_inspection(
    store: Arc<SqliteHubStore>,
    execution_guard: RunExecutionGuard,
    workspace: PathBuf,
    inspection: RunInspection,
    check: Option<Arc<dyn RunExecutionCheck>>,
) -> Result<ResumePreparation, Box<dyn Error>> {
    from_inspection_with_anchor(
        store,
        execution_guard,
        workspace,
        inspection,
        check,
        None,
        None,
    )
}

/// A control worker must keep its selected directory pinned across the gap
/// between accepting the request and starting even a deterministic read.
pub(super) fn from_inspection_with_anchor(
    store: Arc<SqliteHubStore>,
    execution_guard: RunExecutionGuard,
    workspace: PathBuf,
    inspection: RunInspection,
    check: Option<Arc<dyn RunExecutionCheck>>,
    anchored: Option<CapStdAgentWorkspace>,
    gate: Option<agent_workspace::Gate>,
) -> Result<ResumePreparation, Box<dyn Error>> {
    let run_id = &inspection.run.run_id;
    let action = validate_resume_selection(&store, run_id, &workspace, &inspection)?;
    let agent_workspace = match anchored {
        Some(root) if root.canonical_path() == workspace => Some(root),
        Some(_) => return Err("local control workspace selection changed".into()),
        None => agent_workspace::open(inspection.run.execution.is_agent(), &workspace)?,
    };
    agent_workspace::validate_execution(&inspection.run.execution, agent_workspace.as_ref())?;
    if matches!(action, ResumeAction::ReconcileCompleted) {
        return Ok(ResumePreparation::ReconcileCompleted {
            store,
            _execution_guard: execution_guard,
        });
    }
    let prompt = persisted_resume_prompt(&inspection)?;
    let history = ConversationHistoryBridge::new(store.clone()).load_before(
        &inspection.run.conversation_id,
        &inspection.run.prompt_id,
        MAX_HISTORY_CONTENT_BYTES,
    )?;
    let (runtime, allowed_capabilities) =
        runtime_for(&inspection.run.execution, gate, agent_workspace, check)?;
    let request = RunRequest {
        session_id: inspection.run.conversation_id.clone(),
        run_id: inspection.run.run_id.clone(),
        prompt,
        system_prompt: inspection.run.execution.system_prompt.clone(),
        workspace,
        allowed_capabilities,
        limits: inspection.run.execution.limits.clone(),
    };
    Ok(ResumePreparation::Execute(Box::new(PreparedResume {
        _execution_guard: execution_guard,
        store,
        runtime,
        request,
        inspection,
        history,
    })))
}

fn runtime_for(
    execution: &RunExecution,
    gate: Option<agent_workspace::Gate>,
    agent_workspace: Option<CapStdAgentWorkspace>,
    check: Option<Arc<dyn RunExecutionCheck>>,
) -> Result<(AgentRuntime, Vec<Capability>), Box<dyn Error>> {
    if let Some(check) = &check {
        check.check()?;
    }
    let provider = run_provider::for_execution(execution)?;
    let (tools, allowed_capabilities) =
        agent_workspace::runtime_tools_with_gate(execution, agent_workspace.as_ref(), gate)?;
    let workspace_factory: Arc<dyn WorkspaceReadFactory> = match agent_workspace {
        Some(root) if !execution.is_agent() => Arc::new(root),
        other => agent_workspace::runtime_factory(execution, other)?,
    };
    let runtime = AgentRuntime::new(provider, tools, workspace_factory);
    let runtime = crate::agent_response_schema::configure_runtime(runtime, execution)?;
    let runtime = match check {
        Some(check) => runtime.with_execution_check(check),
        None => runtime,
    };
    Ok((runtime, allowed_capabilities))
}

fn validate_resume_selection(
    store: &Arc<SqliteHubStore>,
    run_id: &str,
    workspace: &std::path::Path,
    inspection: &RunInspection,
) -> Result<ResumeAction, Box<dyn Error>> {
    validate_project_binding(store, run_id, workspace, inspection)?;
    match &inspection.recovery.state {
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Completed { .. },
        } => Ok(ResumeAction::ReconcileCompleted),
        RunRecoveryState::Terminal { .. } => {
            Err(format!("Run {run_id} is already terminal; resume is not applicable").into())
        }
        RunRecoveryState::PendingTool { calls } => {
            let name = calls.first().map_or("unknown", |call| call.name.as_str());
            Err(format!(
                "Run {run_id} has a pending tool effect ({name}); resume refuses automatic replay"
            )
            .into())
        }
        RunRecoveryState::Incomplete => Ok(ResumeAction::Execute),
    }
}
