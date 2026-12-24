use super::{
    Command, GlobalOptions, GovernanceCommand, GovernanceJournalCommand, GroupAnalysisCommand,
    GroupCommand, GroupExecutionCommand, GroupGraphCommand, GroupGraphRunCommand,
    GroupGraphRunContractCommand, GroupGraphRunDispatchCommand, GroupGraphRunScheduleCommand,
    GroupGraphRunScheduledContractCommand, GroupGraphRunScheduledContractProviderRequestCommand,
    GroupGraphRunScheduledContractSuccessorCommand, GroupPanelCommand, GroupRunCommand,
    GroupSynthesisCommand, PromptCommand, RemoteCommand, RunCommand, SessionCommand, usage,
};

pub(super) fn validate_options(options: &GlobalOptions, command: &Command) -> Result<(), String> {
    validate_scope_options(options, command)?;
    validate_execution_options(options, command)
}

fn validate_scope_options(options: &GlobalOptions, command: &Command) -> Result<(), String> {
    validate_local_state_scope(options, command)?;
    validate_management_scope(options, command)?;
    validate_group_execution_scope(options, command)?;
    require_project(options, command)
}

fn validate_local_state_scope(options: &GlobalOptions, command: &Command) -> Result<(), String> {
    if options.state_dir.is_some()
        && (matches!(command, Command::Device(_))
            || matches!(command, Command::Remote(remote) if !matches!(remote, RemoteCommand::SessionsImport { .. })))
    {
        return Err(format!(
            "--state-dir is not valid for this command\n\n{}",
            usage()
        ));
    }
    Ok(())
}

fn validate_management_scope(options: &GlobalOptions, command: &Command) -> Result<(), String> {
    if options.project.is_some() && options.group.is_some() {
        return Err(format!(
            "-C/--project and --group are mutually exclusive\n\n{}",
            usage()
        ));
    }
    if (options.project.is_some() || options.group.is_some())
        && matches!(
            command,
            Command::HubBackup
                | Command::Prompt(_)
                | Command::Device(_)
                | Command::Remote(_)
                | Command::Governance(_)
                | Command::Group(_)
                | Command::Run(
                    RunCommand::List { .. }
                        | RunCommand::IntentProfile { .. }
                        | RunCommand::Show { .. }
                        | RunCommand::Explain { .. }
                        | RunCommand::Lineage { .. },
                )
        )
    {
        return Err(format!(
            "project/group selectors are not valid for this management command\n\n{}",
            usage()
        ));
    }
    Ok(())
}

fn validate_group_execution_scope(
    options: &GlobalOptions,
    command: &Command,
) -> Result<(), String> {
    if options.group.is_some()
        && matches!(
            command,
            Command::Demo(_)
                | Command::Agent(_)
                | Command::Changes(_)
                | Command::Tui(_)
                | Command::Runtime(_)
                | Command::Run(
                    RunCommand::Start { .. }
                        | RunCommand::PrepareIntent { .. }
                        | RunCommand::ExecuteIntent { .. }
                        | RunCommand::IntentQueue(_)
                        | RunCommand::Resume { .. }
                        | RunCommand::Restart { .. }
                        | RunCommand::Branch { .. }
                )
        )
    {
        return Err(format!(
            "--group is not valid for local execution\n\n{}",
            usage()
        ));
    }
    Ok(())
}

fn require_project(options: &GlobalOptions, command: &Command) -> Result<(), String> {
    if matches!(command, Command::Tui(_)) && (options.project.is_none() || options.json) {
        return Err("tui requires -C/--project PATH and cannot be combined with --json".into());
    }
    if matches!(command, Command::Runtime(_)) && options.project.is_none() {
        return Err("runtime requires -C/--project PATH".into());
    }
    if let Command::Changes(op) = command
        && options.project.is_none()
    {
        return Err(format!("{} requires -C/--project PATH", op.name()));
    }
    if matches!(command, Command::Agent(_)) && options.project.is_none() {
        return Err(format!("agent requires -C/--project PATH\n\n{}", usage()));
    }
    if let Some(operation) = project_required_operation(command)
        && options.project.is_none()
    {
        return Err(format!(
            "run {operation} requires -C/--project PATH\n\n{}",
            usage()
        ));
    }
    Ok(())
}

fn project_required_operation(command: &Command) -> Option<&'static str> {
    match command {
        Command::Run(RunCommand::Start { .. }) => Some("start"),
        Command::Run(RunCommand::PrepareIntent { .. }) => Some("prepare-intent"),
        Command::Run(RunCommand::ExecuteIntent { .. }) => Some("execute-intent"),
        Command::Run(RunCommand::IntentQueue(_)) => Some("local intent management"),
        Command::Run(RunCommand::Resume { .. }) => Some("resume"),
        Command::Run(RunCommand::Restart { .. }) => Some("restart"),
        Command::Run(RunCommand::Branch { .. }) => Some("branch"),
        _ => None,
    }
}

fn dispatch_claim_key_error(command: &Command) -> Option<&'static str> {
    match command {
        Command::Group(GroupCommand::Analysis(GroupAnalysisCommand::Send { .. })) => Some(
            "--idempotency-key is not valid for group analysis send; ANALYSIS_ID owns the single dispatch claim",
        ),
        Command::Group(GroupCommand::Synthesis(GroupSynthesisCommand::Send { .. })) => Some(
            "--idempotency-key is not valid for group synthesis send; SYNTHESIS_ID owns the single dispatch claim",
        ),
        Command::Group(GroupCommand::Graph(GroupGraphCommand::Run(
            GroupGraphRunCommand::Dispatch(GroupGraphRunDispatchCommand::Execute { .. }),
        ))) => Some(
            "--idempotency-key is not valid for graph dispatch execute; GRAPH_RUN_ID owns the single dispatch claim",
        ),
        Command::Group(GroupCommand::Graph(GroupGraphCommand::Run(
            GroupGraphRunCommand::Dispatch(GroupGraphRunDispatchCommand::Adjudicate { .. }),
        ))) => Some(
            "--idempotency-key is not valid for graph dispatch adjudicate; GRAPH_RUN_ID owns the single dispatch claim",
        ),
        Command::Group(GroupCommand::Graph(GroupGraphCommand::Run(
            GroupGraphRunCommand::Step(_),
        ))) => Some(
            "--idempotency-key is not valid for graph run step; expected request and authorization anchors own the single dispatch claim",
        ),
        Command::Group(GroupCommand::Graph(GroupGraphCommand::Run(
            GroupGraphRunCommand::ScheduledContract(
                GroupGraphRunScheduledContractCommand::ProviderRequest(
                    GroupGraphRunScheduledContractProviderRequestCommand::Execute { .. },
                ),
            ),
        ))) => Some(
            "--idempotency-key is not valid for scheduled dispatch execute; PROVIDER_REQUEST_ID owns the single dispatch claim",
        ),
        _ => None,
    }
}

fn accepts_idempotency_key(command: &Command) -> bool {
    if let Command::Group(group) = command {
        return group_accepts_idempotency_key(group);
    }
    matches!(
        command,
        Command::Session(SessionCommand::New { .. })
            | Command::Prompt(PromptCommand::Add { .. })
            | Command::Remote(
                RemoteCommand::SessionsCreate { .. }
                    | RemoteCommand::PromptsAdd { .. }
                    | RemoteCommand::PromptsReceipt { .. }
                    | RemoteCommand::PendingRunIntentSubmit { .. }
                    | RemoteCommand::SchedulerSelectionLease { .. }
                    | RemoteCommand::SchedulerSelectionLeaseRenew { .. }
                    | RemoteCommand::SchedulerSelectionLeaseRelease { .. }
                    | RemoteCommand::ExecutionConsentGrant { .. }
                    | RemoteCommand::ExecutionConsentRevoke { .. },
            )
            | Command::Run(
                RunCommand::Start { .. } | RunCommand::Restart { .. } | RunCommand::Branch { .. },
            )
            | Command::Agent(_)
            | Command::Governance(GovernanceCommand::Journal(
                GovernanceJournalCommand::Append { .. },
            ))
    )
}

fn group_accepts_idempotency_key(command: &GroupCommand) -> bool {
    matches!(
        command,
                GroupCommand::Create { .. }
                    | GroupCommand::Add { .. }
                    | GroupCommand::Analysis(GroupAnalysisCommand::Prepare { .. })
                    | GroupCommand::Execution(GroupExecutionCommand::Start { .. })
                    | GroupCommand::Graph(
                        GroupGraphCommand::Prepare { .. }
                            | GroupGraphCommand::Run(
                                GroupGraphRunCommand::Prepare { .. }
                                    | GroupGraphRunCommand::Contract(
                                        GroupGraphRunContractCommand::Admit { .. },
                                    )
                                    | GroupGraphRunCommand::Schedule(
                                        GroupGraphRunScheduleCommand::Admit { .. },
                                    )
                                    | GroupGraphRunCommand::ScheduledContract(
                                        GroupGraphRunScheduledContractCommand::Admit { .. }
                                            | GroupGraphRunScheduledContractCommand::Successor(
                                                GroupGraphRunScheduledContractSuccessorCommand::Admit { .. },
                                            )
                                            | GroupGraphRunScheduledContractCommand::ProviderRequest(
                                                GroupGraphRunScheduledContractProviderRequestCommand::Prepare { .. },
                                            ),
                                    )
                                    | GroupGraphRunCommand::Dispatch(
                                        GroupGraphRunDispatchCommand::Prepare { .. },
                                    ),
                            ),
                    )
                    | GroupCommand::Panel(GroupPanelCommand::Prepare { .. })
                    | GroupCommand::Run(GroupRunCommand::Prepare { .. })
                    | GroupCommand::Synthesis(GroupSynthesisCommand::Prepare { .. })
            )
}

fn validate_execution_options(options: &GlobalOptions, command: &Command) -> Result<(), String> {
    if options.idempotency_key.is_some() && matches!(command, Command::Agent(a) if a.review) {
        return Err(
            "use changes start and select the returned workspace for keyed Agent requests".into(),
        );
    }
    if options.json && matches!(command, Command::Remote(RemoteCommand::Tui)) {
        return Err(format!(
            "remote tui cannot be combined with --json\n\n{}",
            usage()
        ));
    }
    if let Some(message) = explicit_key_requirement(command)
        && options.idempotency_key.is_none()
    {
        return Err(format!("{message}\n\n{}", usage()));
    }
    if options.read_path.is_some()
        && !matches!(
            command,
            Command::Demo(_) | Command::Run(RunCommand::Start { .. })
        )
    {
        return Err(format!(
            "--read is only valid for demo or run start\n\n{}",
            usage()
        ));
    }
    if options.idempotency_key.is_some()
        && let Some(message) = dispatch_claim_key_error(command)
    {
        return Err(format!("{message}\n\n{}", usage()));
    }
    if options.idempotency_key.is_some() && !accepts_idempotency_key(command) {
        return Err(format!(
            "--idempotency-key is only valid for mutating commands\n\n{}",
            usage()
        ));
    }
    Ok(())
}

fn explicit_key_requirement(command: &Command) -> Option<&'static str> {
    match command {
        Command::Governance(GovernanceCommand::Journal(GovernanceJournalCommand::Append {
            ..
        })) => Some("governance journal append requires an explicit --idempotency-key"),
        Command::Remote(
            RemoteCommand::SessionsCreate { .. }
            | RemoteCommand::PromptsAdd { .. }
            | RemoteCommand::PromptsReceipt { .. }
            | RemoteCommand::PendingRunIntentSubmit { .. }
            | RemoteCommand::SchedulerSelectionLease { .. }
            | RemoteCommand::SchedulerSelectionLeaseRenew { .. }
            | RemoteCommand::SchedulerSelectionLeaseRelease { .. }
            | RemoteCommand::ExecutionConsentGrant { .. }
            | RemoteCommand::ExecutionConsentRevoke { .. },
        ) => Some("remote writes require an explicit --idempotency-key"),
        Command::Run(RunCommand::Start { live: true, .. }) => {
            Some("--live requires an explicit --idempotency-key")
        }
        Command::Run(RunCommand::Restart { .. }) => {
            Some("run restart requires an explicit --idempotency-key")
        }
        Command::Run(RunCommand::Branch { .. }) => {
            Some("run branch requires an explicit --idempotency-key")
        }
        _ => None,
    }
}
