//! Command approval has its own ID namespace and never opens a checkpoint.
use super::is_hex;
use serde_json::Value;
use std::{collections::VecDeque, fmt::Write};

#[derive(Debug, Eq, PartialEq)]
pub(crate) enum CommandReview {
    List {
        all: bool,
    },
    Show {
        id: String,
    },
    Decide {
        id: String,
        digest: String,
        approve: bool,
    },
}

impl CommandReview {
    pub(crate) fn valid_id(id: &str) -> bool {
        id.strip_prefix("cmd-").is_some_and(|s| is_hex(s, 32))
    }

    #[cfg(unix)]
    pub(crate) fn execute(
        &self,
        args: &crate::args::Args,
        original: &super::CapStdAgentWorkspace,
    ) -> Result<Value, &'static str> {
        use crate::command_approval;
        match self {
            Self::List { all } => command_approval::list(args, original, *all),
            Self::Show { id } => command_approval::show(args, original, id),
            Self::Decide {
                id,
                digest,
                approve,
            } => command_approval::decide(args, original, id, digest, *approve),
        }
    }
}

pub(super) fn parse(op: &str, tokens: &mut VecDeque<String>) -> Result<CommandReview, String> {
    if op == "commands" {
        let all = match tokens.pop_front().as_deref() {
            None => false,
            Some("--all") if tokens.is_empty() => true,
            _ => return Err("usage: approvals commands [--all]".into()),
        };
        return Ok(CommandReview::List { all });
    }
    let id = tokens
        .pop_front()
        .filter(|s| CommandReview::valid_id(s))
        .ok_or("expected a valid command ID")?;
    match op {
        "command" if tokens.is_empty() => Ok(CommandReview::Show { id }),
        "approve" | "reject" => {
            if tokens.len() != 2 || tokens.pop_front().as_deref() != Some("--confirm") {
                return Err("expected --confirm COMMAND_SHA256 from the reviewed command".into());
            }
            let digest = tokens
                .pop_front()
                .filter(|s| is_hex(s, 64))
                .ok_or("invalid command SHA-256")?;
            Ok(CommandReview::Decide {
                id,
                digest,
                approve: op == "approve",
            })
        }
        _ => Err("usage: approvals command ID".into()),
    }
}

pub(super) fn render(value: &Value) {
    if let Some(rows) = value["commands"].as_array() {
        if rows.is_empty() && value["truncated"] != true {
            eprintln!("No matching command approvals for this project.");
        }
        for row in rows {
            metadata(row);
            eprintln!();
        }
        if value["truncated"] == true {
            eprintln!("Partial listing. Use approvals command ID for a specific command.");
        } else if !rows.is_empty() {
            eprintln!("Inspect the full command with approvals command ID before deciding.");
        }
        return;
    }
    metadata(value);
    for field in ["workspace", "cwd", "program"] {
        if let Some(text) = value[field].as_str() {
            eprintln!("{field}: {}", quote_command_text(text));
        }
    }
    if let Some(argv) = value["argv"].as_array() {
        eprintln!("argv ({}):", argv.len());
        for (index, arg) in argv.iter().enumerate() {
            if let Some(text) = arg.as_str() {
                eprintln!("  argv[{index}]: {}", quote_command_text(text));
            }
        }
    }
    if value["replayed"] == true {
        eprintln!("Replayed the previous receipt. No new action taken.");
    }
    if value["status"] == "approved" {
        eprintln!("Approval alone does not confirm execution.");
    }
}

fn metadata(value: &Value) {
    for field in ["command_id", "status", "command_sha256"] {
        if let Some(text) = value[field].as_str() {
            eprintln!("{field}: {}", text.escape_default());
        }
    }
    for field in ["run_id", "tool_call_id"] {
        if let Some(text) = value[field].as_str() {
            eprintln!("{field}: {}", quote_command_text(text));
        }
    }
    if let Some(approved) = value["approved"].as_bool() {
        eprintln!("approved: {approved}");
    }
    for field in [
        "tool_started_sequence",
        "created_at_ms",
        "expires_at_ms",
        "decided_at_ms",
        "timeout_ms",
    ] {
        if let Some(number) = value[field].as_u64() {
            eprintln!("{field}: {number}");
        }
    }
}

// Both terminals use printable ASCII JSON. This distinguishes empty strings,
// literal backslashes, terminal controls and Unicode direction overrides.
pub(crate) fn quote_command_text(text: &str) -> String {
    let json = serde_json::to_string(text).expect("strings serialize as JSON");
    let mut out = String::with_capacity(json.len());
    for ch in json.chars() {
        if (' '..='~').contains(&ch) {
            out.push(ch);
        } else {
            for unit in ch.encode_utf16(&mut [0; 2]) {
                write!(out, "\\u{unit:04x}").expect("write to string");
            }
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::quote_command_text as quoted;

    #[test]
    fn quoted_arguments_are_distinct_and_cannot_rewrite_the_terminal() {
        assert_eq!(quoted(""), "\"\"");
        assert_eq!(quoted(" a b "), "\" a b \"");
        assert_eq!(quoted("\"\\n\n"), "\"\\\"\\\\n\\n\"");
        assert_eq!(quoted("\x1b[2J\u{202e}"), "\"\\u001b[2J\\u202e\"");
        for original in ["\x7f", "\u{200b}", "🚀", "👩\u{200d}💻", " ", "\\u001b"] {
            let encoded = quoted(original);
            assert!(encoded.bytes().all(|b| (b' '..=b'~').contains(&b)));
            assert_eq!(serde_json::from_str::<String>(&encoded).unwrap(), original);
        }
    }
}
