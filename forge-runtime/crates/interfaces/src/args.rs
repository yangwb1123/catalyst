use std::{collections::VecDeque, env, path::PathBuf};
#[path = "agent_args.rs"]
mod agent_args;
#[path = "args_validation.rs"]
mod args_validation;
#[path = "args/basic.rs"]
mod basic_args;
#[path = "args/tui.rs"]
mod tui;
pub use tui::TuiOptions;
#[path = "device_args.rs"]
mod device_args;
#[path = "governance_journal/args.rs"]
mod governance_journal_args;
#[path = "group_analysis_args.rs"]
mod group_analysis_args;
#[path = "group_args.rs"]
mod group_args;
#[path = "group_commands.rs"]
mod group_commands;
#[path = "group_agent_graph/args.rs"]
pub(crate) mod group_graph_args;
#[path = "group_panel_args.rs"]
mod group_panel_args;
#[path = "group_synthesis_args.rs"]
mod group_synthesis_args;
#[path = "remote_args.rs"]
mod remote_args;
#[path = "run_args.rs"]
mod run_args;
pub use agent_args::{AgentArgs, AgentCommand};
pub(crate) use agent_args::{MAX_PROMPT_BYTES, validate_prompt};
pub use basic_args::{PromptCommand, SessionCommand};
pub use device_args::{DeviceCommand, DeviceInventoryCommand, DevicePlacementCommand};
pub use governance_journal_args::{GovernanceCommand, GovernanceJournalCommand};
pub use group_commands::{
    GroupAnalysisCommand, GroupCommand, GroupExecutionCommand, GroupGraphCommand,
    GroupGraphRunCommand, GroupGraphRunContractCommand, GroupGraphRunControlCommand,
    GroupGraphRunControllerCommand, GroupGraphRunControllerStartOptions,
    GroupGraphRunControllerStepOptions, GroupGraphRunDispatchCommand,
    GroupGraphRunReadyStepOptions, GroupGraphRunScheduleCommand,
    GroupGraphRunScheduledContractCommand, GroupGraphRunScheduledContractProviderRequestCommand,
    GroupGraphRunScheduledContractSuccessorCommand, GroupPanelCommand, GroupRunCommand,
    GroupSynthesisCommand, WaveAdmitExecutionOptions,
};
pub(crate) use remote_args::parse_scope;
pub use remote_args::{PromptPageCursor, RemoteCommand, RemoteConversationScope};
pub use run_args::{IntentQueueCommand, RunCommand};
#[derive(Debug, Eq, PartialEq)]
pub struct Args {
    pub state_dir: Option<PathBuf>,
    pub project: Option<PathBuf>,
    pub group: Option<String>,
    pub idempotency_key: Option<String>,
    pub json: bool,
    pub command: Command,
}

#[derive(Debug, Eq, PartialEq)]
pub enum Command {
    Hub,
    HubStatus, // readiness probe (no migration)
    HubBackup,
    Session(SessionCommand),
    Prompt(PromptCommand),
    Device(DeviceCommand),
    Remote(RemoteCommand),
    Governance(GovernanceCommand),
    Group(GroupCommand),
    Run(RunCommand),
    Agent(AgentArgs),
    Tui(TuiOptions),
    Runtime(crate::local_runtime::Command),
    Changes(crate::changes::Command),
    Demo(DemoArgs),
    Help,
    Version,
}

#[derive(Debug, Eq, PartialEq)]
pub struct DemoArgs {
    pub read_path: String,
    pub prompt: String,
}

#[derive(Default)]
struct GlobalOptions {
    state_dir: Option<PathBuf>,
    project: Option<PathBuf>,
    group: Option<String>,
    idempotency_key: Option<String>,
    read_path: Option<String>,
    json: bool,
    legacy_demo: bool,
    version: bool,
}

impl Args {
    pub fn parse() -> Result<Self, String> {
        parse_tokens(env::args().skip(1))
    }
}

fn parse_global_options(tokens: &mut VecDeque<String>) -> Result<GlobalOptions, String> {
    let mut options = GlobalOptions::default();
    loop {
        match tokens.front().map(String::as_str) {
            Some("--state-dir") => {
                tokens.pop_front();
                options.state_dir = Some(PathBuf::from(next_value(tokens, "--state-dir")?));
            }
            Some("-C" | "--project" | "--workspace") => {
                let option = tokens.pop_front().expect("matched token exists");
                options.project = Some(PathBuf::from(next_value(tokens, &option)?));
                options.legacy_demo |= option == "--workspace";
            }
            Some("--group") => {
                tokens.pop_front();
                options.group = Some(next_value(tokens, "--group")?);
            }
            Some("--idempotency-key") => {
                parse_idempotency_key(tokens, &mut options)?;
            }
            Some("--read") => {
                tokens.pop_front();
                options.read_path = Some(next_value(tokens, "--read")?);
                options.legacy_demo = true;
            }
            Some("--json") => {
                tokens.pop_front();
                options.json = true;
            }
            Some("--version" | "-V") if !options.version => {
                tokens.pop_front();
                options.version = true;
            }
            Some("--version" | "-V") => {
                return Err("--version/-V was specified more than once".into());
            }
            Some("--help" | "-h") => {
                tokens.clear();
                tokens.push_back("help".into());
                return Ok(options);
            }
            Some(value) if value.starts_with('-') => {
                return Err(format!("unknown option '{value}'\n\n{}", usage()));
            }
            _ => return Ok(options),
        }
    }
}

fn parse_idempotency_key(
    tokens: &mut VecDeque<String>,
    options: &mut GlobalOptions,
) -> Result<(), String> {
    if options.idempotency_key.is_some() {
        return Err(format!(
            "--idempotency-key was specified more than once\n\n{}",
            usage()
        ));
    }
    tokens.pop_front();
    options.idempotency_key = Some(next_value(tokens, "--idempotency-key")?);
    Ok(())
}

fn parse_command(
    tokens: &mut VecDeque<String>,
    options: &mut GlobalOptions,
) -> Result<Command, String> {
    if options.version {
        require_empty(tokens)?;
        return Ok(Command::Version);
    }
    let Some(first) = tokens.pop_front() else {
        return Ok(Command::Hub);
    };
    let positional = positional_or_demo(&first, tokens.front().map(String::as_str), options)?;
    if is_command(&first) && !positional {
        return parse_named_command(&first, tokens, options);
    }
    if options.legacy_demo {
        tokens.push_front(first);
        return parse_demo(tokens, options);
    }
    if options.project.is_some() || options.group.is_some() {
        return Err(format!("unexpected argument '{first}'\n\n{}", usage()));
    }
    options.project = Some(PathBuf::from(first));
    let Some(command) = tokens.pop_front() else {
        return Ok(Command::Hub);
    };
    if !is_command(&command) {
        return Err(format!(
            "expected a command after the project path, got '{command}'\n\n{}",
            usage()
        ));
    }
    parse_named_command(&command, tokens, options)
}

// Preserve legacy positional project paths and demo prompts. Never reinterpret
// approval decisions or runtime operations as a prompt for the demo reader.
fn positional_or_demo(
    first: &str,
    next: Option<&str>,
    options: &GlobalOptions,
) -> Result<bool, String> {
    if options.legacy_demo {
        if first == "approvals" || (first == "runtime" && crate::local_runtime::is_method(next)) {
            return Err(format!(
                "{first} commands require -C PATH and do not accept global --read or --workspace"
            ));
        }
        return Ok(matches!(first, "runtime" | "changes" | "tui"));
    }
    Ok(options.project.is_none()
        && matches!(first, "changes" | "tui" | "approvals")
        && (next.is_some_and(is_command) || (first != "tui" && next.is_none())))
}

fn is_command(value: &str) -> bool {
    matches!(
        value,
        "session"
            | "prompt"
            | "device"
            | "governance"
            | "group"
            | "run"
            | "agent"
            | "changes"
            | "approvals"
            | "tui"
            | "runtime"
            | "demo"
            | "help"
            | "status"
            | "backup"
            | "remote"
    )
}

pub(crate) fn parse_tokens(tokens: impl IntoIterator<Item = String>) -> Result<Args, String> {
    let mut tokens: VecDeque<_> = tokens.into_iter().collect();
    let mut options = parse_global_options(&mut tokens)?;
    let command = parse_command(&mut tokens, &mut options)?;
    if matches!(command, Command::Tui(_)) && options.project.is_none() {
        options.project = Some(PathBuf::from("."));
    }
    args_validation::validate_options(&options, &command)?;
    Ok(Args {
        state_dir: options.state_dir,
        project: options.project,
        group: options.group,
        idempotency_key: options.idempotency_key,
        json: options.json,
        command,
    })
}

fn parse_named_command(
    command: &str,
    tokens: &mut VecDeque<String>,
    options: &mut GlobalOptions,
) -> Result<Command, String> {
    match command {
        "session" => basic_args::parse_session(tokens),
        "prompt" => basic_args::parse_prompt(tokens),
        "device" => device_args::parse(tokens),
        "remote" => remote_args::parse(tokens),
        "governance" => governance_journal_args::parse(tokens),
        "group" => group_args::parse(tokens, &mut options.idempotency_key),
        "run" => run_args::parse(tokens, options),
        "agent" => Ok(Command::Agent(agent_args::parse(tokens)?)),
        "changes" => crate::changes::parse(tokens).map(Command::Changes),
        "approvals" => crate::changes::parse_approval(tokens).map(Command::Changes),
        "runtime" => crate::local_runtime::parse(tokens).map(Command::Runtime),
        "tui" => tui::parse(tokens).map(Command::Tui),
        "demo" => parse_demo(tokens, options),
        "status" => {
            require_empty(tokens)?;
            Ok(Command::HubStatus)
        }
        "backup" => {
            // A one-token command would be treated as a project path by old
            // binaries, which open the Hub for migration before path validation.
            if tokens.pop_front().as_deref() != Some("create") {
                return Err(format!("expected 'backup create'\n\n{}", usage()));
            }
            require_empty(tokens)?;
            Ok(Command::HubBackup)
        }
        "help" => {
            require_empty(tokens)?;
            Ok(Command::Help)
        }
        _ => unreachable!("command was checked before dispatch"),
    }
}

fn parse_optional_id_and_limit(
    tokens: &mut VecDeque<String>,
) -> Result<(Option<String>, usize), String> {
    let id = match tokens.front().map(String::as_str) {
        Some("--limit") | None => None,
        Some(_) => tokens.pop_front(),
    };
    let mut limit = 50;
    if tokens.front().is_some_and(|value| value == "--limit") {
        tokens.pop_front();
        let value = next_value(tokens, "--limit")?;
        limit = value
            .parse()
            .map_err(|_| format!("invalid --limit '{value}'"))?;
    }
    require_empty(tokens)?;
    Ok((id, limit))
}

fn parse_demo(
    tokens: &mut VecDeque<String>,
    options: &mut GlobalOptions,
) -> Result<Command, String> {
    if tokens.front().is_some_and(|value| value == "--read") {
        tokens.pop_front();
        options.read_path = Some(next_value(tokens, "--read")?);
    }
    let prompt = required_text(tokens, "demo prompt")?;
    Ok(Command::Demo(DemoArgs {
        read_path: options
            .read_path
            .take()
            .unwrap_or_else(|| "README.md".into()),
        prompt,
    }))
}

pub(crate) fn next_value(tokens: &mut VecDeque<String>, option: &str) -> Result<String, String> {
    tokens
        .pop_front()
        .ok_or_else(|| format!("{option} requires a value"))
}

fn required_text(tokens: &mut VecDeque<String>, field: &str) -> Result<String, String> {
    if tokens.is_empty() {
        return Err(format!("{field} is required\n\n{}", usage()));
    }
    Ok(drain_text(tokens))
}

fn drain_text(tokens: &mut VecDeque<String>) -> String {
    tokens.drain(..).collect::<Vec<_>>().join(" ")
}

pub(crate) fn require_empty(tokens: &VecDeque<String>) -> Result<(), String> {
    tokens.front().map_or(Ok(()), |value| {
        Err(format!(
            "unexpected argument '{}'\n\n{}",
            crate::group_context_output::terminal_text(value),
            usage()
        ))
    })
}

pub fn usage() -> &'static str {
    crate::cli_usage::TEXT
}

#[cfg(test)]
#[path = "device_args_tests.rs"]
mod device_arg_tests;
#[cfg(test)]
#[path = "group_analysis_args_tests.rs"]
mod group_analysis_tests;
#[cfg(test)]
#[path = "group_execution_args_tests.rs"]
mod group_execution_tests;
#[cfg(test)]
#[path = "group_agent_graph/dispatch_args_tests.rs"]
mod group_graph_dispatch_tests;
#[cfg(test)]
#[path = "group_agent_graph/args_tests.rs"]
mod group_graph_tests;
#[cfg(test)]
#[path = "group_run_args_tests.rs"]
mod group_run_tests;
#[cfg(test)]
#[path = "run_branch_args_tests.rs"]
mod run_branch_tests;

#[cfg(test)]
#[path = "intent_run/args_tests.rs"]
mod intent_run_tests;
#[cfg(test)]
#[path = "args_tests.rs"]
mod tests;

#[cfg(test)]
#[path = "args/version_tests.rs"]
mod version_tests;

#[cfg(test)]
#[path = "group_panel_args_tests.rs"]
mod group_panel_tests;

#[cfg(test)]
#[path = "governance_journal/args_tests.rs"]
mod governance_journal_tests;
#[cfg(test)]
#[path = "group_synthesis_args_tests.rs"]
mod group_synthesis_tests;
