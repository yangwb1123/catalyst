use std::{error::Error, io::Read, sync::Arc};

use crate::{
    agent_acceptance::{Plan, Status},
    agent_response_schema,
    args::{AgentArgs, AgentCommand, Args, MAX_PROMPT_BYTES, validate_prompt},
    run_command::{self, AgentAccess, StartMode, StartOptions, StartOutput},
    run_provider,
    runtime_application::{HubService, RunService, validate_idempotency_key},
    runtime_domain::{
        AgentResponseSchemaConfig, BeginRun, BeginRunDisposition, BeginRunResult,
        BeginRunWithPrompt, Conversation, ConversationScope, RUN_STORE_VERSION, RunExecution,
        RunOutcome,
    },
    state_path::{hub_database_path, idempotency_key, unique_id, unix_time_millis},
};
use forge_runtime_infrastructure::{CapStdAgentWorkspace, SqliteHubStore};

#[path = "agent_failure.rs"]
mod failure;
#[path = "agent_start_output.rs"]
mod start_output;

pub(crate) use failure::error_code;
use failure::{SelectionField, idempotency_conflict, stable_execution_error, stable_setup_error};

const DEFAULT_SESSION_TITLE: &str = "Forge Dev Agent";

struct PreparedPrompt {
    session_id: String,
    prompt_id: String,
}

#[derive(Clone, Copy)]
struct AgentRequest<'a> {
    prompt: &'a str,
    session: Option<&'a str>,
    model: Option<&'a str>,
    response_schema: Option<&'a str>,
    dev: bool,
    max_turns: u32,
    max_tool_calls: u32,
    max_output_tokens: u32,
}

type AgentResult = Result<(RunOutcome, Option<Status>), Box<dyn Error>>;

pub async fn run(args: &Args, agent: &AgentArgs) -> AgentResult {
    let request = agent_request(agent);
    validate_agent_preflight(args, &request)?;
    let prompt = resolve_prompt(request.prompt, &mut std::io::stdin().lock())?;
    let workspace = selected_workspace(args)?;
    let gate = agent
        .command_wait_ms
        .map(|ms| crate::agent_workspace::Gate::new(args, &workspace, ms))
        .transpose()?;
    let mut review = agent
        .review
        .then(|| crate::changes::begin(args, &workspace))
        .transpose()?;
    let workspace = review
        .as_ref()
        .map_or(workspace, crate::changes::Review::workspace);
    let plan = agent
        .accept
        .then(|| Plan::prepare(&workspace))
        .transpose()?;
    execute(
        args,
        request,
        prompt,
        workspace,
        plan,
        review.as_mut(),
        gate,
    )
    .await
}

fn configure_agent(
    request: AgentRequest<'_>,
    workspace: &CapStdAgentWorkspace,
    access: AgentAccess,
    format: Option<&AgentResponseSchemaConfig>,
) -> Result<RunExecution, Box<dyn Error>> {
    requested_execution(
        workspace,
        access,
        request.model,
        request.max_turns,
        request.max_tool_calls,
        request.max_output_tokens,
        format,
    )
}

async fn execute(
    args: &Args,
    request: AgentRequest<'_>,
    prompt: String,
    agent_workspace: CapStdAgentWorkspace,
    plan: Option<Plan>,
    mut review: Option<&mut crate::changes::Review>,
    gate: Option<crate::agent_workspace::Gate>,
) -> AgentResult {
    let project_path = agent_workspace.canonical_path().to_path_buf();
    let response_format = agent_response_schema::load(request.response_schema, &project_path)?;
    let access = if gate.is_some() {
        AgentAccess::Guarded
    } else {
        agent_access(request.dev)
    };
    let execution = configure_agent(request, &agent_workspace, access, response_format.as_ref())?;
    let (prepared, seed, store) =
        prepare_prompt(args, &prompt, request.session, &project_path, &execution)
            .map_err(stable_setup_error)?;
    if seed.disposition == BeginRunDisposition::Created {
        if let Some(review) = review.as_mut() {
            review.bind(&seed.run.run_id)?;
        }
        start_output::announce(
            args,
            &prepared,
            &seed.run.run_id,
            request.dev,
            gate.is_some(),
        );
    }
    let run_id = seed.run.run_id.clone();
    let result = run_command::start_seeded_agent(
        start_options(args, &prepared, request, access, response_format.as_ref()),
        seed,
        store,
        project_path,
        agent_workspace,
        gate,
    )
    .await
    .map_err(stable_execution_error);
    finish_plan(plan, review, result, &run_id, args.json).await
}

async fn finish_plan(
    plan: Option<Plan>,
    review: Option<&mut crate::changes::Review>,
    result: Result<run_command::AgentExecution, Box<dyn Error>>,
    run_id: &str,
    json: bool,
) -> AgentResult {
    let status = match plan {
        Some(plan) => {
            let skip = match &result {
                Ok(run) if run.replayed => Some("replayed_run"),
                Ok(run) if matches!(run.outcome, RunOutcome::Completed { .. }) => None,
                _ => Some("agent_incomplete"),
            };
            let receipt = plan.finish(run_id, skip, json).await;
            let status = receipt.status;
            if let Some(review) = review {
                review.record_acceptance(receipt)?;
            }
            Some(status)
        }
        None => None,
    };
    result.map(|run| (run.outcome, status))
}

fn agent_request(agent: &AgentArgs) -> AgentRequest<'_> {
    let AgentCommand::Run {
        prompt,
        session,
        model,
        response_schema,
        dev,
        max_turns,
        max_tool_calls,
        max_output_tokens,
    } = &agent.command;
    AgentRequest {
        prompt,
        session: session.as_deref(),
        model: model.as_deref(),
        response_schema: response_schema.as_deref(),
        dev: *dev,
        max_turns: *max_turns,
        max_tool_calls: *max_tool_calls,
        max_output_tokens: *max_output_tokens,
    }
}

fn validate_agent_preflight(args: &Args, request: &AgentRequest<'_>) -> Result<(), Box<dyn Error>> {
    #[cfg(not(unix))]
    if request.response_schema.is_some() {
        return Err(Box::new(
            agent_response_schema::SchemaSelectionError::Unsupported,
        ));
    }
    if let Some(key) = args.idempotency_key.as_deref() {
        validate_idempotency_key(key)?;
    }
    run_provider::preflight_agent(request.model)
}

fn start_options<'a>(
    args: &Args,
    prepared: &'a PreparedPrompt,
    request: AgentRequest<'a>,
    access: AgentAccess,
    response_format: Option<&'a AgentResponseSchemaConfig>,
) -> StartOptions<'a> {
    StartOptions {
        conversation_id: &prepared.session_id,
        prompt_id: &prepared.prompt_id,
        read_path: "README.md",
        allowed_read_paths: &[],
        mode: StartMode::Agent(access),
        model: request.model,
        response_format,
        max_output_tokens: request.max_output_tokens,
        output: if args.json {
            StartOutput::JsonLines
        } else {
            StartOutput::Human
        },
        max_turns: request.max_turns,
        max_tool_calls: request.max_tool_calls,
    }
}

fn resolve_prompt(argument: &str, input: &mut impl Read) -> Result<String, Box<dyn Error>> {
    if argument != "-" {
        return Ok(argument.into());
    }
    let limit = u64::try_from(MAX_PROMPT_BYTES.saturating_add(1)).unwrap_or(u64::MAX);
    let mut bytes = Vec::with_capacity(MAX_PROMPT_BYTES.min(8 * 1024));
    input.take(limit).read_to_end(&mut bytes)?;
    if bytes.len() > MAX_PROMPT_BYTES {
        return Err(format!("agent prompt may contain at most {MAX_PROMPT_BYTES} bytes").into());
    }
    let prompt = String::from_utf8(bytes).map_err(|_| "agent stdin prompt must be valid UTF-8")?;
    validate_prompt(&prompt).map_err(|error| -> Box<dyn Error> { error.into() })?;
    Ok(prompt)
}

fn agent_access(dev: bool) -> AgentAccess {
    if dev {
        AgentAccess::Dev
    } else {
        AgentAccess::ReadOnly
    }
}

fn prepare_prompt(
    args: &Args,
    prompt: &str,
    selected_session: Option<&str>,
    project_path: &std::path::Path,
    execution: &RunExecution,
) -> Result<(PreparedPrompt, BeginRunResult, Arc<SqliteHubStore>), Box<dyn Error>> {
    let database = hub_database_path(args.state_dir.as_deref())?;
    let store = Arc::new(SqliteHubStore::open(database)?);
    let service = HubService::new(store.clone());
    if let Some(key) = args.idempotency_key.as_deref()
        && let Some(prepared) = replay_existing_prompt(
            &service,
            &RunService::new(store.clone()),
            key,
            project_path,
            selected_session,
            prompt,
            execution,
        )?
    {
        let (prepared, seed) = prepared;
        return Ok((prepared, seed, store));
    }
    let (prepared, seed) = begin_new_prompt(
        args,
        prompt,
        selected_session,
        project_path,
        execution,
        &service,
        &store,
    )?;
    Ok((prepared, seed, store))
}

fn begin_new_prompt(
    args: &Args,
    prompt: &str,
    selected_session: Option<&str>,
    project_path: &std::path::Path,
    execution: &RunExecution,
    service: &HubService,
    store: &Arc<SqliteHubStore>,
) -> Result<(PreparedPrompt, BeginRunResult), Box<dyn Error>> {
    let project = service.open_project(project_path)?;
    let scope = ConversationScope::Project(project.id.clone());
    let session = resolve_session(service, &scope, selected_session, &project.id)?;
    let prompt_key = args
        .idempotency_key
        .clone()
        .unwrap_or_else(|| idempotency_key("agent-prompt"));
    let run_key = args
        .idempotency_key
        .clone()
        .unwrap_or_else(|| idempotency_key("run"));
    let seed = RunService::new(store.clone()).begin_run_with_prompt(&BeginRunWithPrompt {
        run: BeginRun {
            v: RUN_STORE_VERSION,
            run_id: unique_id("run"),
            conversation_id: session.id,
            prompt_id: unique_id("prompt"),
            project_id: project.id,
            execution: execution.clone(),
            idempotency_key: run_key,
            created_at_ms: unix_time_millis(),
        },
        prompt_content: prompt.into(),
        prompt_idempotency_key: prompt_key,
    })?;
    Ok(prepared_seed(seed))
}

#[allow(clippy::too_many_arguments)]
fn requested_execution(
    workspace: &CapStdAgentWorkspace,
    access: AgentAccess,
    model: Option<&str>,
    max_turns: u32,
    max_tool_calls: u32,
    max_output_tokens: u32,
    response_format: Option<&AgentResponseSchemaConfig>,
) -> Result<RunExecution, Box<dyn Error>> {
    Ok(run_command::execution_for_opened(
        &StartOptions {
            conversation_id: "preflight",
            prompt_id: "preflight",
            read_path: "README.md",
            allowed_read_paths: &[],
            mode: StartMode::Agent(access),
            model,
            response_format,
            max_output_tokens,
            output: StartOutput::Human,
            max_turns,
            max_tool_calls,
        },
        Some(workspace),
    )?)
}

#[allow(clippy::too_many_arguments)]
fn replay_existing_prompt(
    hub: &HubService,
    runs: &RunService,
    key: &str,
    project_path: &std::path::Path,
    selected_session: Option<&str>,
    prompt: &str,
    execution: &RunExecution,
) -> Result<Option<(PreparedPrompt, BeginRunResult)>, Box<dyn Error>> {
    let Some(existing) = runs.find_run_by_idempotency_key(key)? else {
        return Ok(None);
    };
    validate_existing_project(hub, project_path, &existing.project_id)?;
    validate_existing_session(hub, &existing, selected_session)?;
    if existing.execution != *execution {
        return Err(idempotency_conflict(SelectionField::Configuration));
    }
    let replayed = runs.begin_run_with_prompt(&BeginRunWithPrompt {
        run: BeginRun {
            v: existing.v,
            run_id: existing.run_id,
            conversation_id: existing.conversation_id,
            prompt_id: existing.prompt_id,
            project_id: existing.project_id,
            execution: execution.clone(),
            idempotency_key: key.into(),
            created_at_ms: existing.created_at_ms,
        },
        prompt_content: prompt.into(),
        prompt_idempotency_key: key.into(),
    })?;
    Ok(Some(prepared_seed(replayed)))
}

fn prepared_seed(seed: BeginRunResult) -> (PreparedPrompt, BeginRunResult) {
    (
        PreparedPrompt {
            session_id: seed.run.conversation_id.clone(),
            prompt_id: seed.run.prompt_id.clone(),
        },
        seed,
    )
}

fn validate_existing_project(
    hub: &HubService,
    requested_path: &std::path::Path,
    existing_id: &str,
) -> Result<(), Box<dyn Error>> {
    let matches = hub
        .project_by_path(requested_path)?
        .is_some_and(|project| project.id == existing_id);
    matches
        .then_some(())
        .ok_or_else(|| idempotency_conflict(SelectionField::Project))
}

fn validate_existing_session(
    hub: &HubService,
    existing: &crate::runtime_domain::RunRecord,
    selected: Option<&str>,
) -> Result<(), Box<dyn Error>> {
    if selected.is_some_and(|session| session != existing.conversation_id) {
        return Err(idempotency_conflict(SelectionField::Session));
    }
    let scope = ConversationScope::Project(existing.project_id.clone());
    let expected = hub
        .session_by_id(&existing.conversation_id)?
        .is_some_and(|session| {
            session.scope == scope && (selected.is_some() || session.title == DEFAULT_SESSION_TITLE)
        });
    expected
        .then_some(())
        .ok_or_else(|| idempotency_conflict(SelectionField::Session))
}

fn selected_workspace(args: &Args) -> Result<CapStdAgentWorkspace, Box<dyn Error>> {
    let path = args
        .project
        .as_deref()
        .ok_or("agent requires a selected Project")?;
    Ok(CapStdAgentWorkspace::open_selected(path)?)
}

fn resolve_session(
    service: &HubService,
    scope: &ConversationScope,
    selected: Option<&str>,
    project_id: &str,
) -> Result<Conversation, Box<dyn Error>> {
    if let Some(id) = selected {
        return service
            .session_by_id(id)?
            .filter(|session| session.scope == *scope)
            .ok_or_else(failure::session_selection_error);
    }
    let key = format!("forge-dev-agent-session:{project_id}");
    Ok(service.create_session(scope, DEFAULT_SESSION_TITLE, &key)?)
}

#[cfg(test)]
mod tests {
    use super::resolve_prompt;
    use crate::args::MAX_PROMPT_BYTES;

    #[test]
    fn stdin_prompt_is_bounded_nonempty_utf8() {
        assert_eq!(
            resolve_prompt("-", &mut "sensitive\nrequest".as_bytes()).unwrap(),
            "sensitive\nrequest"
        );
        assert!(resolve_prompt("-", &mut "   ".as_bytes()).is_err());
        assert!(resolve_prompt("-", &mut [0xff].as_slice()).is_err());
        assert!(resolve_prompt("-", &mut vec![b'x'; MAX_PROMPT_BYTES + 1].as_slice()).is_err());
        assert_eq!(
            resolve_prompt("literal", &mut std::io::empty()).unwrap(),
            "literal"
        );
    }
}
