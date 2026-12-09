use std::{
    error::Error,
    fmt::Write as _,
    fs::{File, OpenOptions},
    io::{self, Read, Write},
    path::{Path, PathBuf},
    process::ExitCode,
    sync::Arc,
};

use forge_runtime_application::{HubService, IntentRunService, RunService};
use forge_runtime_domain::{
    ConversationOwner, LocalIntentRunProfile, MAX_CONVERSATION_OWNER_ISSUER_BYTES,
    MAX_CONVERSATION_OWNER_SUBJECT_BYTES, MAX_CONVERSATION_OWNER_TENANT_BYTES, PrepareIntentRun,
    RunRecoveryState,
};
use forge_runtime_infrastructure::SqliteHubStore;
use serde::Deserialize;
use serde_json::{Value, json};

use crate::{
    agent_workspace,
    args::{Args, IntentQueueCommand, RunCommand},
    state_path::{canonical_project, hub_database_path},
};

const MAX_PROFILE_FILE_BYTES: u64 = 65_537;
const MAX_OWNER_FILE_BYTES: u64 = 4_096;
mod dispatch;
mod explanation;
mod failure;
mod queue;
pub(crate) use dispatch::execute_run;

pub(crate) fn execute(args: &Args, command: &RunCommand) -> ExitCode {
    let result = match command {
        RunCommand::IntentQueue(command) => queue::execute(args, command),
        RunCommand::IntentProfile { profile } => describe_profile(profile),
        RunCommand::PrepareIntent {
            intent_id,
            owner,
            profile,
        } => prepare(args, intent_id, owner, profile),
        _ => Err("unsupported local intent operation".into()),
    };
    match result.and_then(|output| write_output(&output, args.json)) {
        Ok(()) => ExitCode::SUCCESS,
        Err(error) => {
            if matches!(
                command,
                RunCommand::IntentQueue(IntentQueueCommand::Explain { .. })
            ) {
                eprintln!(
                    "local intent explanation failed: {}",
                    failure::error_code(error.as_ref())
                );
            } else {
                eprintln!(
                    "local intent operation failed: {}",
                    failure::error_code(error.as_ref())
                );
            }
            ExitCode::FAILURE
        }
    }
}

fn read_profile(path: &Path) -> Result<LocalIntentRunProfile, Box<dyn Error>> {
    let bytes = bounded_file(path, MAX_PROFILE_FILE_BYTES)?;
    Ok(LocalIntentRunProfile::from_bytes(&bytes)?)
}

fn describe_profile(path: &Path) -> Result<Value, Box<dyn Error>> {
    let profile = read_profile(path)?;
    let mut digest = String::with_capacity(64);
    for byte in profile.digest()? {
        write!(&mut digest, "{byte:02x}")?;
    }
    Ok(json!({
        "v": 1, "type": "intent_run_profile", "profile_id": profile.profile_id,
        "profile_sha256": digest, "external_effects": false,
    }))
}

fn prepare(
    args: &Args,
    intent_id: &str,
    owner_path: &Path,
    profile_path: &Path,
) -> Result<Value, Box<dyn Error>> {
    let setup = select_setup(args, owner_path, profile_path)?.open(intent_id)?;
    let prepared = IntentRunService::new(setup.store.clone()).prepare(&setup.request)?;
    preparation_output(setup.store, &prepared)
}

struct IntentSetup {
    store: Arc<SqliteHubStore>,
    workspace: PathBuf,
    request: PrepareIntentRun,
}

struct SelectedIntentSetup {
    database: PathBuf,
    workspace: PathBuf,
    owner: ConversationOwner,
    profile: LocalIntentRunProfile,
}

fn select_setup(
    args: &Args,
    owner_path: &Path,
    profile_path: &Path,
) -> Result<SelectedIntentSetup, Box<dyn Error>> {
    let profile = read_profile(profile_path)?;
    let owner = read_owner(owner_path)?;
    let selected = args
        .project
        .as_deref()
        .ok_or("local intent execution requires a Project")?;
    let workspace = canonical_project(selected)?;
    let opened = agent_workspace::open(profile.execution.is_agent(), &workspace)?;
    agent_workspace::validate_execution(&profile.execution, opened.as_ref())?;
    let database = hub_database_path(args.state_dir.as_deref())?;
    if !database.is_file() {
        return Err("local intent execution requires an existing Hub".into());
    }
    Ok(SelectedIntentSetup {
        database,
        workspace,
        owner,
        profile,
    })
}

impl SelectedIntentSetup {
    fn open(self, intent_id: &str) -> Result<IntentSetup, Box<dyn Error>> {
        let store = Arc::new(SqliteHubStore::open(self.database)?);
        let project = HubService::new(store.clone())
            .project_by_path(&self.workspace)?
            .ok_or("selected Project is not registered in this Hub")?;
        Ok(IntentSetup {
            store,
            workspace: self.workspace,
            request: PrepareIntentRun {
                owner: self.owner,
                intent_id: intent_id.into(),
                project_id: project.id,
                profile: self.profile,
            },
        })
    }
}

fn preparation_output(
    store: Arc<SqliteHubStore>,
    prepared: &forge_runtime_domain::PreparedIntentRun,
) -> Result<Value, Box<dyn Error>> {
    let inspection = RunService::new(store).inspect_run(&prepared.result.run.run_id)?;
    let state = match &inspection.recovery.state {
        RunRecoveryState::Terminal { .. } => "terminal",
        RunRecoveryState::PendingTool { .. } => "pending_tool_effect",
        RunRecoveryState::Incomplete if inspection.events.len() == 2 => "ready_to_resume",
        RunRecoveryState::Incomplete => "incomplete",
    };
    Ok(json!({
        "v": 1, "type": "intent_run_prepared", "intent_id": prepared.intent_id,
        "run_id": inspection.run.run_id, "disposition": prepared.result.disposition,
        "state": state, "journal_events": inspection.events.len(),
        "resume_required": matches!(state, "ready_to_resume" | "incomplete"),
        "external_effects": false,
    }))
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct OwnerInput {
    issuer: String,
    subject: String,
    tenant_id: String,
}

fn read_owner(path: &Path) -> Result<ConversationOwner, Box<dyn Error>> {
    let bytes = bounded_file(path, MAX_OWNER_FILE_BYTES)?;
    let input: OwnerInput = serde_json::from_slice(&bytes)?;
    for (value, limit) in [
        (&input.issuer, MAX_CONVERSATION_OWNER_ISSUER_BYTES),
        (&input.subject, MAX_CONVERSATION_OWNER_SUBJECT_BYTES),
        (&input.tenant_id, MAX_CONVERSATION_OWNER_TENANT_BYTES),
    ] {
        if value.trim().is_empty() || value.len() > limit || value.chars().any(char::is_control) {
            return Err("local intent owner is invalid".into());
        }
    }
    Ok(ConversationOwner {
        issuer: input.issuer,
        subject: input.subject,
        tenant_id: input.tenant_id,
    })
}

fn bounded_file(path: &Path, maximum: u64) -> Result<Vec<u8>, Box<dyn Error>> {
    let file = open_regular(path)?;
    if file.metadata()?.len() > maximum {
        return Err("local intent input file exceeds its byte limit".into());
    }
    let mut bytes = Vec::new();
    file.take(maximum + 1).read_to_end(&mut bytes)?;
    if u64::try_from(bytes.len())? > maximum {
        return Err("local intent input file exceeds its byte limit".into());
    }
    Ok(bytes)
}

fn open_regular(path: &Path) -> Result<File, Box<dyn Error>> {
    let mut options = OpenOptions::new();
    options.read(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK);
    }
    let file = options.open(path)?;
    if !file.metadata()?.is_file() {
        return Err("local intent input must be a regular file".into());
    }
    Ok(file)
}

fn write_output(output: &Value, json_output: bool) -> Result<(), Box<dyn Error>> {
    let mut writer = io::stdout().lock();
    if json_output {
        serde_json::to_writer_pretty(&mut writer, output)?;
        writeln!(writer)?;
    } else if output["type"] == "intent_run_executed" {
        dispatch::write_human(&mut writer, output)?;
    } else if output["type"]
        .as_str()
        .is_some_and(|kind| kind.starts_with("local_intent_"))
    {
        queue::write_human(&mut writer, output)?;
    } else if output["type"] == "intent_run_profile" {
        writeln!(
            writer,
            "profile {} sha256={}",
            output["profile_id"], output["profile_sha256"]
        )?;
    } else {
        writeln!(
            writer,
            "intent {} bound to Run {}: {}",
            output["intent_id"], output["run_id"], output["state"]
        )?;
        if output["resume_required"] == true {
            writeln!(
                writer,
                "Execute explicitly with: run resume {}",
                output["run_id"]
            )?;
        }
    }
    Ok(())
}
