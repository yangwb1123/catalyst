use std::{collections::VecDeque, path::PathBuf};

use forge_runtime_domain::{MAX_LOCAL_INTENT_PAGE_LIMIT, PendingRunIntentCursor};

use super::{Command, RunCommand, next_value, set_once, with_usage};

#[derive(Debug, Eq, PartialEq)]
pub enum IntentQueueCommand {
    List {
        owner: PathBuf,
        limit: usize,
        before: Option<PendingRunIntentCursor>,
    },
    Show {
        owner: PathBuf,
        intent_id: String,
    },
    Explain {
        owner: PathBuf,
        intent_id: String,
    },
    Cancel {
        owner: PathBuf,
        intent_id: String,
    },
}

pub(super) fn parse(operation: &str, tokens: &mut VecDeque<String>) -> Result<Command, String> {
    let intent_id = if operation == "list-intents" {
        None
    } else {
        Some(next_value(tokens, operation)?)
    };
    let mut owner = None;
    let mut limit = None;
    let mut before = None;
    while let Some(flag) = tokens.pop_front() {
        match flag.as_str() {
            "--owner" => set_once(&mut owner, PathBuf::from(next_value(tokens, &flag)?), &flag)?,
            "--limit" if operation == "list-intents" => {
                let value = next_value(tokens, &flag)?
                    .parse::<usize>()
                    .map_err(|_| with_usage("invalid local intent page limit"))?;
                if !(1..=MAX_LOCAL_INTENT_PAGE_LIMIT).contains(&value) {
                    return Err(with_usage("local intent page limit must be 1..=25"));
                }
                set_once(&mut limit, value, &flag)?;
            }
            "--before" if operation == "list-intents" => {
                set_once(&mut before, cursor(&next_value(tokens, &flag)?)?, &flag)?;
            }
            _ => return Err(with_usage(&format!("unknown {operation} option '{flag}'"))),
        }
    }
    let owner = owner.ok_or_else(|| with_usage("local intent management requires --owner FILE"))?;
    let command = match (operation, intent_id) {
        ("list-intents", None) => IntentQueueCommand::List {
            owner,
            limit: limit.unwrap_or(MAX_LOCAL_INTENT_PAGE_LIMIT),
            before,
        },
        ("show-intent", Some(intent_id)) => IntentQueueCommand::Show { owner, intent_id },
        ("explain-intent", Some(intent_id)) => IntentQueueCommand::Explain { owner, intent_id },
        ("cancel-intent", Some(intent_id)) => IntentQueueCommand::Cancel { owner, intent_id },
        _ => return Err(with_usage("unsupported local intent command")),
    };
    Ok(Command::Run(RunCommand::IntentQueue(command)))
}

fn cursor(value: &str) -> Result<PendingRunIntentCursor, String> {
    let invalid = || with_usage("--before requires TIMESTAMP_MS:INTENT_ID");
    let (time, id) = value.split_once(':').ok_or_else(invalid)?;
    if time.is_empty() || !time.bytes().all(|byte| byte.is_ascii_digit()) {
        return Err(invalid());
    }
    let submitted_at_ms = time.parse::<u64>().map_err(|_| invalid())?;
    if i64::try_from(submitted_at_ms).is_err()
        || id.is_empty()
        || id.len() > forge_runtime_domain::MAX_HUB_ENTITY_ID_BYTES
        || id.trim() != id
        || id.chars().any(char::is_control)
    {
        return Err(invalid());
    }
    Ok(PendingRunIntentCursor {
        submitted_at_ms,
        intent_id: id.into(),
    })
}
