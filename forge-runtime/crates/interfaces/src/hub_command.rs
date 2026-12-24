use std::{
    error::Error,
    io::{self, Read},
    path::Path,
    sync::Arc,
};

use forge_runtime_infrastructure::{SqliteHubStore, backup_hub};

use crate::{
    args::{
        Args, Command, GroupCommand, GroupExecutionCommand, GroupRunCommand, PromptCommand,
        RunCommand, SessionCommand,
    },
    group_context_output::GroupContextView,
    group_execution_output::GroupExecutionInspectionView,
    group_run_output::GroupRunSnapshotView,
    hub_output::{CliOutput, OutputKind, RemoteStatus, RunExplanationView},
    run_lineage_output::RunLineageView,
    runtime_application::{
        GroupExecutionService, GroupRunService, HubService, MAX_PROMPT_BYTES, RunService,
    },
    runtime_domain::{
        BeginGroupExecution, ConversationScope, GROUP_EXECUTION_VERSION, GROUP_RUN_VERSION,
        GroupContextPolicy, GroupExecutionMode, PrepareGroupRun,
    },
    state_path::{
        canonical_project, hub_database_path, idempotency_key, unique_id, unix_time_millis,
    },
};

pub fn execute(args: &Args) -> Result<CliOutput, Box<dyn Error>> {
    let database = hub_database_path(args.state_dir.as_deref())?;
    // Both maintenance commands must precede the migration-capable store opener.
    match args.command {
        Command::HubStatus => return hub_status(&database),
        Command::HubBackup => {
            let snapshot = backup_hub(&database)?;
            return Ok(CliOutput::new(OutputKind::HubBackup(snapshot)));
        }
        _ => {}
    }
    if let Command::Run(command) = &args.command
        && is_read_only_run(command)
    {
        let store = Arc::new(SqliteHubStore::open_existing_current_read_only(database)?);
        return execute_run(&RunService::new(store), command);
    }
    execute_writable(args, Arc::new(SqliteHubStore::open(database)?))
}

fn execute_writable(args: &Args, store: Arc<SqliteHubStore>) -> Result<CliOutput, Box<dyn Error>> {
    let service = HubService::new(store.clone());
    let group_runs = GroupRunService::new(store.clone());
    let group_executions = GroupExecutionService::new(store.clone());
    match &args.command {
        Command::Hub => show_hub(&service, args.project.as_deref(), args.group.as_deref()),
        Command::Session(command) => execute_session(
            &service,
            args.project.as_deref(),
            args.group.as_deref(),
            args.idempotency_key.as_deref(),
            command,
        ),
        Command::Prompt(command) => {
            execute_prompt(&service, args.idempotency_key.as_deref(), command)
        }
        Command::Group(command) => execute_group(
            &service,
            &group_runs,
            &group_executions,
            args.idempotency_key.as_deref(),
            command,
        ),
        Command::Run(command) => execute_run(&RunService::new(store), command),
        Command::Governance(_) => {
            Err("governance journal must use the dedicated journal path".into())
        }
        Command::HubStatus
        | Command::HubBackup
        | Command::Agent(_)
        | Command::Changes(_)
        | Command::Tui(_)
        | Command::Runtime(_)
        | Command::Demo(_)
        | Command::Device(_)
        | Command::Remote(_)
        | Command::Version
        | Command::Help => Err("command is not a Hub operation".into()),
    }
}

fn is_read_only_run(command: &RunCommand) -> bool {
    matches!(
        command,
        RunCommand::List { .. }
            | RunCommand::Show { .. }
            | RunCommand::Explain { .. }
            | RunCommand::Lineage { .. }
    )
}

fn execute_run(service: &RunService, command: &RunCommand) -> Result<CliOutput, Box<dyn Error>> {
    match command {
        RunCommand::List {
            conversation_id,
            limit,
        } => Ok(CliOutput::new(OutputKind::Runs {
            runs: service.list_runs(conversation_id.as_deref(), *limit)?,
        })),
        RunCommand::Show { run_id } => Ok(CliOutput::new(OutputKind::Run {
            inspection: service.inspect_run(run_id)?,
        })),
        RunCommand::Explain { run_id } => Ok(CliOutput::new(OutputKind::RunExplanation {
            explanation: RunExplanationView::from_inspection(&service.inspect_run(run_id)?)
                .map_err(|error| -> Box<dyn Error> { error.into() })?,
        })),
        RunCommand::Lineage { run_id } => Ok(CliOutput::new(OutputKind::RunLineage {
            view: RunLineageView::new(run_id, service.run_lineage(run_id)?),
        })),
        RunCommand::Start { .. }
        | RunCommand::IntentProfile { .. }
        | RunCommand::PrepareIntent { .. }
        | RunCommand::ExecuteIntent { .. }
        | RunCommand::IntentQueue(_)
        | RunCommand::Resume { .. }
        | RunCommand::Restart { .. }
        | RunCommand::Branch { .. } => {
            Err("run execution commands must use the runtime execution path".into())
        }
    }
}

fn show_hub(
    service: &HubService,
    project: Option<&Path>,
    group: Option<&str>,
) -> Result<CliOutput, Box<dyn Error>> {
    let scope = selected_scope(service, project, group)?;
    let snapshot = match &scope {
        ConversationScope::Global => service.global_snapshot()?,
        ConversationScope::Project(id) => service.project_snapshot(id)?,
        ConversationScope::Group(id) => service.group_snapshot(id)?,
    };
    Ok(CliOutput::new(OutputKind::Hub {
        snapshot,
        remote: RemoteStatus::NotConfigured,
    }))
}

fn execute_session(
    service: &HubService,
    project: Option<&Path>,
    group: Option<&str>,
    supplied_key: Option<&str>,
    command: &SessionCommand,
) -> Result<CliOutput, Box<dyn Error>> {
    let scope = selected_scope(service, project, group)?;
    match command {
        SessionCommand::List => Ok(CliOutput::new(OutputKind::Sessions {
            sessions: service.list_sessions(&scope)?,
            scope,
        })),
        SessionCommand::New { title } => {
            let key = operation_key(supplied_key, "session");
            let session = service.create_session(&scope, title, &key)?;
            Ok(CliOutput::new(OutputKind::SessionCreated { session }))
        }
    }
}

fn execute_prompt(
    service: &HubService,
    supplied_key: Option<&str>,
    command: &PromptCommand,
) -> Result<CliOutput, Box<dyn Error>> {
    match command {
        PromptCommand::Add {
            conversation_id,
            text,
        } => {
            let content = prompt_content(text)?;
            let key = operation_key(supplied_key, "prompt");
            let prompt = service.append_prompt(conversation_id, "user", &content, &key)?;
            Ok(CliOutput::new(OutputKind::PromptAdded {
                prompt: prompt.into(),
            }))
        }
        PromptCommand::List {
            conversation_id,
            limit,
        } => Ok(CliOutput::new(OutputKind::Prompts {
            prompts: service.list_prompts(conversation_id.as_deref(), *limit)?,
        })),
    }
}

fn execute_group(
    service: &HubService,
    group_runs: &GroupRunService,
    group_executions: &GroupExecutionService,
    supplied_key: Option<&str>,
    command: &GroupCommand,
) -> Result<CliOutput, Box<dyn Error>> {
    match command {
        GroupCommand::Analysis(_) => {
            Err("group analysis must use the dedicated model-analysis path".into())
        }
        GroupCommand::Graph(_) => Err("group graph must use the dedicated Agent-graph path".into()),
        GroupCommand::Panel(_) => {
            Err("group panel must use the dedicated analysis-panel path".into())
        }
        GroupCommand::Synthesis(_) => Err("group synthesis requires its dedicated path".into()),
        GroupCommand::Create { name } => {
            let key = operation_key(supplied_key, "group");
            let group = service.create_group(name, &key)?;
            Ok(CliOutput::new(OutputKind::GroupCreated { group }))
        }
        GroupCommand::Add {
            group_id,
            project,
            role,
        } => {
            let canonical = canonical_project(project)?;
            let key = operation_key(supplied_key, "group-link");
            let member = service.add_project_path_to_group(group_id, &canonical, role, &key)?;
            Ok(CliOutput::new(OutputKind::GroupLinked { member }))
        }
        GroupCommand::Context {
            group_id,
            include_content,
            max_bytes,
        } => {
            let slice = service.group_context(group_id, *max_bytes)?;
            Ok(CliOutput::new(OutputKind::GroupContext {
                context: GroupContextView::from_slice(slice, *include_content),
            }))
        }
        GroupCommand::Execution(command) => {
            execute_group_execution(group_executions, supplied_key, command)
        }
        GroupCommand::Run(command) => execute_group_run(group_runs, supplied_key, command),
        GroupCommand::List => Ok(CliOutput::new(OutputKind::Groups {
            groups: service.list_groups()?,
        })),
    }
}

fn execute_group_execution(
    service: &GroupExecutionService,
    supplied_key: Option<&str>,
    command: &GroupExecutionCommand,
) -> Result<CliOutput, Box<dyn Error>> {
    match command {
        GroupExecutionCommand::Start { group_run_id } => {
            start_group_execution(service, supplied_key, group_run_id)
        }
        GroupExecutionCommand::Show { execution_id } => {
            let inspection = service.inspect(execution_id)?;
            Ok(CliOutput::new(OutputKind::GroupExecution {
                inspection: GroupExecutionInspectionView::from(inspection),
            }))
        }
        GroupExecutionCommand::List {
            group_run_id,
            limit,
        } => Ok(CliOutput::new(OutputKind::GroupExecutions {
            metadata_only: true,
            source_and_journal_validated: false,
            inspect_with: "group execution show EXECUTION_ID",
            executions: service.list(group_run_id.as_deref(), *limit)?,
        })),
    }
}

fn start_group_execution(
    service: &GroupExecutionService,
    supplied_key: Option<&str>,
    group_run_id: &str,
) -> Result<CliOutput, Box<dyn Error>> {
    let supplied_key = supplied_key.ok_or_else(|| {
        io::Error::new(
            io::ErrorKind::InvalidInput,
            "group execution start requires an explicit idempotency key for durable recovery",
        )
    })?;
    let result = service.start(&BeginGroupExecution {
        v: GROUP_EXECUTION_VERSION,
        execution_id: unique_id("group-execution"),
        group_run_id: group_run_id.to_owned(),
        mode: GroupExecutionMode::OfflineSnapshotValidation,
        idempotency_key: supplied_key.to_owned(),
        created_at_ms: unix_time_millis(),
    })?;
    Ok(CliOutput::new(OutputKind::GroupExecutionStarted {
        disposition: result.disposition,
        inspection: GroupExecutionInspectionView::from(result.inspection),
    }))
}

fn execute_group_run(
    service: &GroupRunService,
    supplied_key: Option<&str>,
    command: &GroupRunCommand,
) -> Result<CliOutput, Box<dyn Error>> {
    match command {
        GroupRunCommand::Prepare {
            group_id,
            include_content,
            max_bytes,
        } => prepare_group_run(
            service,
            supplied_key,
            group_id,
            *max_bytes,
            *include_content,
        ),
        GroupRunCommand::Show {
            run_id,
            include_content,
        } => {
            let snapshot = service.inspect(run_id)?;
            Ok(CliOutput::new(OutputKind::GroupRun {
                snapshot: GroupRunSnapshotView::from_snapshot(snapshot, *include_content),
            }))
        }
        GroupRunCommand::List { group_id, limit } => Ok(CliOutput::new(OutputKind::GroupRuns {
            runs: service.list(group_id.as_deref(), *limit)?,
        })),
    }
}

fn prepare_group_run(
    service: &GroupRunService,
    supplied_key: Option<&str>,
    group_id: &str,
    max_bytes: usize,
    include_content: bool,
) -> Result<CliOutput, Box<dyn Error>> {
    let policy = GroupContextPolicy {
        max_total_content_bytes: max_bytes,
        ..GroupContextPolicy::default()
    };
    let result = service.prepare(&PrepareGroupRun {
        v: GROUP_RUN_VERSION,
        run_id: unique_id("group-run"),
        group_id: group_id.to_owned(),
        policy,
        idempotency_key: operation_key(supplied_key, "group-run"),
        created_at_ms: unix_time_millis(),
    })?;
    Ok(CliOutput::new(OutputKind::GroupRunPrepared {
        disposition: result.disposition,
        snapshot: GroupRunSnapshotView::from_snapshot(result.snapshot, include_content),
    }))
}

fn open_project_scope(
    service: &HubService,
    project: &Path,
) -> Result<ConversationScope, Box<dyn Error>> {
    let canonical = canonical_project(project)?;
    let project = service.open_project(&canonical)?;
    Ok(ConversationScope::Project(project.id))
}

fn selected_scope(
    service: &HubService,
    project: Option<&Path>,
    group: Option<&str>,
) -> Result<ConversationScope, Box<dyn Error>> {
    if let Some(path) = project {
        return open_project_scope(service, path);
    }
    Ok(group.map_or(ConversationScope::Global, |id| {
        ConversationScope::Group(id.to_owned())
    }))
}

fn operation_key(supplied: Option<&str>, operation: &str) -> String {
    supplied.map_or_else(|| idempotency_key(operation), str::to_owned)
}

fn prompt_content(argument: &str) -> Result<String, io::Error> {
    if argument != "-" {
        return Ok(argument.to_owned());
    }
    let mut content = String::new();
    let limit = u64::try_from(MAX_PROMPT_BYTES + 1).expect("prompt limit fits in u64");
    io::stdin().take(limit).read_to_string(&mut content)?;
    Ok(content)
}

/// `hub_status` — readiness probe: reports the stored schema version, the
/// expected (current) version, whether a migration is pending, and the
/// number of snapshot files in backups/. Does NOT migrate or create the hub
/// (Stage-06 High follow-up).
fn hub_status(database: &Path) -> Result<CliOutput, Box<dyn Error>> {
    let stored = forge_runtime_infrastructure::hub_schema_version(database)?;
    let expected = forge_runtime_infrastructure::CURRENT_SCHEMA_VERSION;
    let backups = database
        .parent()
        .map(|dir| dir.join("backups"))
        .filter(|dir| dir.symlink_metadata().is_ok_and(|meta| meta.is_dir()))
        .and_then(|dir| std::fs::read_dir(dir).ok())
        .map_or(0, |entries| {
            entries.filter_map(Result::ok).filter(is_snapshot).count()
        });
    Ok(CliOutput {
        v: 1,
        kind: OutputKind::HubStatus {
            schema_version: stored,
            expected_schema_version: expected,
            migration_pending: stored > 0 && stored < expected,
            backups,
            healthy: stored == expected || stored == 0,
        },
    })
}

fn is_snapshot(entry: &std::fs::DirEntry) -> bool {
    let filename = entry.file_name();
    let Some((version, suffix)) = filename
        .to_str()
        .and_then(|name| name.strip_prefix("hub-v"))
        .and_then(|name| name.strip_suffix(".sqlite3"))
        .and_then(|name| name.split_once('-'))
    else {
        return false;
    };
    let manual = suffix
        .strip_prefix("manual-")
        .is_some_and(|id| id.len() == 16 && id.bytes().all(|byte| byte.is_ascii_alphanumeric()));
    let automatic = suffix
        .strip_prefix("before-upgrade-")
        .is_some_and(|stamp| !stamp.is_empty() && stamp.bytes().all(|byte| byte.is_ascii_digit()));
    (manual || automatic)
        && version
            .parse::<u32>()
            .is_ok_and(|n| n > 0 && n.to_string() == version)
        && entry.file_type().is_ok_and(|kind| kind.is_file())
}
