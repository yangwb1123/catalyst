use std::{
    error::Error,
    io::Write,
    path::{Component, PathBuf},
    sync::Arc,
};

use forge_runtime_application::{HubService, IntentRunService};
use forge_runtime_domain::{LocalIntentPageRequest, LocalIntentSelection};
use forge_runtime_infrastructure::SqliteHubStore;
use serde_json::{Value, json};

use crate::{
    args::{Args, IntentQueueCommand},
    state_path::{canonical_project, hub_database_path},
};

pub(super) fn execute(args: &Args, command: &IntentQueueCommand) -> Result<Value, Box<dyn Error>> {
    let owner_path = match command {
        IntentQueueCommand::List { owner, .. }
        | IntentQueueCommand::Show { owner, .. }
        | IntentQueueCommand::Cancel { owner, .. } => owner,
    };
    let owner = super::read_owner(owner_path)?;
    let (store, project_id) =
        project_store(args, matches!(command, IntentQueueCommand::Cancel { .. }))?;
    let service = IntentRunService::new(store);
    match command {
        IntentQueueCommand::List { limit, before, .. } => {
            let page = service.list(&LocalIntentPageRequest {
                owner,
                project_id,
                limit: *limit,
                before: before.clone(),
            })?;
            Ok(json!({"v":1, "type":"local_intent_page", "page":page, "external_effects":false}))
        }
        IntentQueueCommand::Show { intent_id, .. } => {
            let intent = service.observe(&LocalIntentSelection {
                owner,
                project_id,
                intent_id: intent_id.clone(),
            })?;
            Ok(
                json!({"v":1, "type":"local_intent_observation", "intent":intent, "external_effects":false}),
            )
        }
        IntentQueueCommand::Cancel { intent_id, .. } => {
            let cancellation = service.cancel(&LocalIntentSelection {
                owner,
                project_id,
                intent_id: intent_id.clone(),
            })?;
            Ok(
                json!({"v":1, "type":"local_intent_cancellation", "cancellation":cancellation, "external_effects":false}),
            )
        }
    }
}

fn project_store(
    args: &Args,
    writable: bool,
) -> Result<(Arc<SqliteHubStore>, String), Box<dyn Error>> {
    let path = selected_path(args)?;
    let database = hub_database_path(args.state_dir.as_deref())?;
    if !database.is_file() {
        return Err("local intent management requires an existing Hub".into());
    }
    let store = Arc::new(if writable {
        SqliteHubStore::open(database)?
    } else {
        SqliteHubStore::open_existing_current_live_read_only(database)?
    });
    let project = HubService::new(store.clone())
        .global_snapshot()?
        .projects
        .into_iter()
        .find(|project| project.path == path)
        .ok_or("selected Project is not registered in this Hub")?;
    Ok((store, project.id))
}

// Cancellation and observation need only a registered Project identity, so an
// absent workspace may be selected by its exact, already canonical absolute path.
fn selected_path(args: &Args) -> Result<PathBuf, Box<dyn Error>> {
    let selected = args
        .project
        .as_deref()
        .ok_or("local intent management requires a Project")?;
    if !selected.try_exists()?
        && selected.is_absolute()
        && selected.components().all(|part| {
            matches!(
                part,
                Component::RootDir | Component::Prefix(_) | Component::Normal(_)
            )
        })
    {
        return Ok(selected.to_path_buf());
    }
    Ok(canonical_project(selected)?)
}

pub(super) fn write_human(writer: &mut impl Write, output: &Value) -> Result<(), Box<dyn Error>> {
    match output["type"].as_str() {
        Some("local_intent_page") => {
            if let Some(intents) = output["page"]["intents"].as_array() {
                for intent in intents {
                    write_summary(writer, intent)?;
                }
                if intents.is_empty() {
                    writeln!(writer, "No local intents.")?;
                }
            }
            if !output["page"]["next_cursor"].is_null() {
                let cursor = &output["page"]["next_cursor"];
                writeln!(
                    writer,
                    "Next page: --before {}:{}",
                    cursor["submitted_at_ms"], cursor["intent_id"]
                )?;
            }
        }
        Some("local_intent_observation") => write_summary(writer, &output["intent"])?,
        Some("local_intent_cancellation") => {
            let receipt = &output["cancellation"];
            writeln!(
                writer,
                "intent {}: {} (Run {})",
                receipt["intent_id"], receipt["disposition"], receipt["run_id"]
            )?;
        }
        _ => return Err("unsupported local intent output".into()),
    }
    Ok(())
}

fn write_summary(writer: &mut impl Write, intent: &Value) -> Result<(), Box<dyn Error>> {
    writeln!(
        writer,
        "intent {}: {} (Run {}, status {})",
        intent["admission"]["intent_id"],
        intent["preparation"],
        intent["run"]["run_id"],
        intent["run"]["status"]
    )?;
    Ok(())
}
