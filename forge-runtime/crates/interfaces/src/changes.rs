//! Local Git checkpoints and explicit approvals for patches or commands.
use crate::{args::Args, group_context_output::terminal_text};
use forge_runtime_infrastructure::CapStdAgentWorkspace;
use serde_json::{Value, json};
use std::{collections::VecDeque, fmt, process::ExitCode};

mod commands;
pub(crate) use commands::CommandReview;
#[cfg(unix)]
pub(crate) use commands::quote_command_text;

#[cfg(unix)]
mod directories;
#[cfg(unix)]
mod files;
#[cfg(unix)]
mod git;
#[cfg(unix)]
mod review;
#[cfg(unix)]
pub(crate) mod store;

#[cfg(unix)]
pub(crate) use review::approvals::execute_approval;

#[derive(Debug, Eq, PartialEq)]
pub(crate) enum Approval {
    List { all: bool },
    Show { id: String, patch: bool },
    Request { id: String, digest: String },
    Approve { id: String, digest: String },
    Reject { id: String, digest: String },
}

#[derive(Debug, Eq, PartialEq)]
pub(crate) enum Command {
    Start,
    List,
    Approval(Approval),
    InvocationApproval(CommandReview),
    Show {
        id: String,
        patch: bool,
    },
    Decide {
        id: String,
        action: Action,
        digest: String,
    },
}

impl Command {
    pub(crate) fn name(&self) -> &'static str {
        match self {
            Self::Approval(_) | Self::InvocationApproval(_) => "approvals",
            _ => "changes",
        }
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub(crate) enum Action {
    Apply,
    Undo,
    Discard,
}

pub(crate) fn is_hex(text: &str, size: usize) -> bool {
    text.len() == size
        && text
            .bytes()
            .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
}

pub(crate) fn valid_id(text: &str) -> bool {
    text.strip_prefix("cp-").is_some_and(|id| is_hex(id, 32))
}

pub(crate) fn parse_approval(tokens: &mut VecDeque<String>) -> Result<Command, String> {
    let op = tokens
        .pop_front()
        .ok_or("expected an approvals operation")?;
    if matches!(op.as_str(), "commands" | "command")
        || (matches!(op.as_str(), "approve" | "reject")
            && tokens.front().is_some_and(|s| s.starts_with("cmd-")))
    {
        return commands::parse(&op, tokens).map(Command::InvocationApproval);
    }
    if op == "list" {
        let all = tokens.front().is_some_and(|s| s == "--all");
        if tokens.len() != usize::from(all) {
            return Err("usage: approvals list [--all]".into());
        }
        return Ok(Command::Approval(Approval::List { all }));
    }
    let id = tokens
        .pop_front()
        .filter(|s| valid_id(s))
        .ok_or("expected a valid checkpoint ID")?;
    if op == "show" {
        let patch = tokens.front().is_some_and(|s| s == "--patch");
        if tokens.len() != usize::from(patch) {
            return Err("usage: approvals show ID [--patch]".into());
        }
        return Ok(Command::Approval(Approval::Show { id, patch }));
    }
    let digest = confirmation(tokens)?;
    let action = match op.as_str() {
        "request" => Approval::Request { id, digest },
        "approve" => Approval::Approve { id, digest },
        "reject" => Approval::Reject { id, digest },
        _ => return Err("unknown approvals operation".into()),
    };
    Ok(Command::Approval(action))
}

pub(crate) fn parse(tokens: &mut VecDeque<String>) -> Result<Command, String> {
    let op = tokens.pop_front().ok_or("expected a changes operation")?;
    if tokens.is_empty() {
        match op.as_str() {
            "start" => return Ok(Command::Start),
            "list" => return Ok(Command::List),
            _ => {}
        }
    }
    let id = tokens
        .pop_front()
        .filter(|s| valid_id(s))
        .ok_or("expected a valid checkpoint ID")?;
    if op == "show" {
        let patch = tokens.front().is_some_and(|s| s == "--patch");
        if tokens.len() != usize::from(patch) {
            return Err("usage: changes show ID [--patch]".into());
        }
        return Ok(Command::Show { id, patch });
    }
    let action = match op.as_str() {
        "apply" => Action::Apply,
        "undo" => Action::Undo,
        "discard" => Action::Discard,
        _ => return Err("unknown changes operation".into()),
    };
    let digest = confirmation(tokens)?;
    Ok(Command::Decide { id, action, digest })
}

fn confirmation(tokens: &mut VecDeque<String>) -> Result<String, String> {
    if tokens.len() != 2 || tokens.pop_front().as_deref() != Some("--confirm") {
        return Err("expected --confirm PATCH_SHA256 from the reviewed patch".into());
    }
    tokens
        .pop_front()
        .filter(|s| is_hex(s, 64))
        .ok_or_else(|| "invalid patch SHA-256".into())
}

#[derive(Debug)]
pub(crate) struct ReviewError(pub &'static str);

impl fmt::Display for ReviewError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "review checkpoint: {}", self.0)
    }
}
impl std::error::Error for ReviewError {}

#[cfg(unix)]
pub(crate) use review::Review;
#[cfg(not(unix))]
pub(crate) struct Review;

#[cfg(not(unix))]
impl Review {
    pub(crate) fn workspace(&self) -> CapStdAgentWorkspace {
        unreachable!()
    }
    pub(crate) fn record_acceptance(
        &mut self,
        _: crate::agent_acceptance::Receipt,
    ) -> Result<(), ReviewError> {
        Err(ReviewError("requires_unix"))
    }
    pub(crate) fn bind(&self, _: &str) -> Result<(), ReviewError> {
        Err(ReviewError("requires_unix"))
    }
}

pub(crate) fn begin(args: &Args, original: &CapStdAgentWorkspace) -> Result<Review, ReviewError> {
    #[cfg(unix)]
    {
        let review = Review::create(args, original).map_err(ReviewError)?;
        let mut line = review.info();
        line["type"] = json!("agent_checkpoint");
        if args.json {
            println!("{line}");
        } else {
            render(&line);
        }
        Ok(review)
    }
    #[cfg(not(unix))]
    {
        let _ = (args, original);
        Err(ReviewError("requires_unix"))
    }
}

pub(crate) fn run(args: &Args, command: &Command) -> ExitCode {
    #[cfg(unix)]
    let result = review::execute(args, command);
    #[cfg(not(unix))]
    let result: Result<Value, &str> = {
        let _ = command;
        Err("requires_unix")
    };
    match result {
        Ok(value) => {
            if args.json {
                println!("{value}");
            } else if matches!(command, Command::InvocationApproval(_)) {
                commands::render(&value);
            } else {
                render(&value);
            }
            ExitCode::SUCCESS
        }
        Err(code) => {
            let name = command.name();
            if args.json {
                eprintln!("{}", json!({"type":format!("{name}_failed"),"code":code}));
            } else {
                eprintln!("{name} failed: {code}");
            }
            ExitCode::FAILURE
        }
    }
}

fn render(value: &Value) {
    if let Some(rows) = value["checkpoints"].as_array() {
        return render_list(value, rows);
    }
    for field in [
        "checkpoint_id",
        "status",
        "workspace",
        "run_id",
        "acceptance",
        "patch_sha256",
        "decision",
    ] {
        if let Some(text) = value[field].as_str() {
            eprintln!("{field}: {}", terminal_text(text));
        }
    }
    for field in ["requested_at_ms", "decided_at_ms"] {
        if let Some(ms) = value[field].as_u64() {
            eprintln!("{field}: {ms}");
        }
    }
    if value["replayed"] == true {
        eprintln!("Replayed the previous receipt. No new action taken.");
    }
    if let Some(items) = value["files"].as_array() {
        eprintln!("{} file(s) changed", items.len());
        for item in items {
            eprintln!(
                "  {} {}",
                item["change"].as_str().unwrap_or("?"),
                visible_patch_text(item["path"].as_str().unwrap_or("?"))
            );
        }
    }
    render_patch(value);
    if value["status"] == "pending" {
        eprintln!(
            "Review from the original project with changes show {} --patch",
            value["checkpoint_id"].as_str().unwrap_or_default()
        );
    }
    if value["status"] == "awaiting_approval" {
        eprintln!("Inspect the sealed proposal with approvals show ID --patch before deciding.");
    }
}

fn render_list(value: &Value, rows: &[Value]) {
    if rows.is_empty() {
        if value["type"] == "approval_list" {
            eprintln!("No matching approvals for this project.");
        } else {
            eprintln!("No review checkpoints for this project.");
        }
    }
    if value["truncated"] == true {
        eprintln!(
            "Partial listing (1024 checkpoints). Use changes show ID for a specific checkpoint."
        );
    }
    for row in rows {
        render(row);
    }
}

fn render_patch(value: &Value) {
    if let Some(patch) = value["patch"].as_str() {
        for line in patch.split_terminator('\n') {
            if let Some(body) = line.strip_prefix(' ') {
                println!(" {}", visible_patch_text(body));
            } else {
                println!("{}", visible_patch_text(line));
            }
        }
    } else if value.get("patch_base64").is_some() {
        eprintln!("Non-UTF-8 patch. Use --json and decode patch_base64.");
    }
}

// Distinguish a literal backslash from escaped control bytes. Make
// trailing spaces countable, including those immediately before CRLF.
pub(crate) fn visible_patch_text(value: &str) -> String {
    let line = value.strip_suffix('\r').unwrap_or(value);
    let trimmed = line.trim_end_matches(' ');
    let mut out = terminal_text(&trimmed.replace('\\', r"\\"));
    for _ in trimmed.len()..line.len() {
        out.push_str(r"\x20");
    }
    if value.ends_with('\r') {
        out.push_str(r"\r");
    }
    out
}
