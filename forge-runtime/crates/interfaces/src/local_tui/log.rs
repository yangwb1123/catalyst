//! Present live events and stored journal events without disclosing raw
//! tool arguments, tool output, provider credentials or provider errors.
use super::text::{safe, wrap};
use serde_json::Value;
use std::collections::VecDeque;

const MAX_CHARS: usize = 128 * 1024;
const MAX_ENTRIES: usize = 512;

#[derive(Default)]
pub(super) struct Trace {
    entries: VecDeque<(&'static str, String)>,
    bytes: usize,
    streaming: bool,
    omitted: bool,
}

pub(super) fn field<'a>(v: &'a Value, key: &str) -> &'a str {
    v[key].as_str().unwrap_or_default()
}

impl Trace {
    pub(super) fn is_empty(&self) -> bool {
        self.entries.is_empty()
    }

    pub(super) fn resuming(&mut self) {
        if self
            .entries
            .back()
            .is_some_and(|(tag, _)| *tag == "Stopped")
            && let Some((_, line)) = self.entries.pop_back()
        {
            self.bytes -= line.len();
        }
        self.push("Run", "resuming");
    }

    pub(super) fn push(&mut self, label: &'static str, value: &str) {
        self.streaming = false;
        let part = &value[..value.floor_char_boundary(MAX_CHARS.min(value.len()))];
        self.entries.push_back((label, part.to_owned()));
        self.bytes += part.len();
        self.omitted |= part.len() != value.len();
        self.trim();
    }

    fn trim(&mut self) {
        while self.bytes > MAX_CHARS || self.entries.len() > MAX_ENTRIES {
            let Some((_, text)) = self.entries.pop_front() else {
                break;
            };
            self.omitted = true;
            self.bytes -= text.len();
        }
    }

    fn delta(&mut self, value: &str) {
        if !self.streaming {
            self.push("Agent", "");
        }
        if let Some((_, text)) = self.entries.back_mut() {
            let budget = MAX_CHARS.saturating_sub(text.len());
            let part = &value[..value.floor_char_boundary(budget.min(value.len()))];
            text.push_str(part);
            self.bytes += part.len();
            self.omitted |= part.len() != value.len();
        }
        self.streaming = true;
        self.trim();
    }

    pub(super) fn event(&mut self, row: &Value) {
        match field(row, "type") {
            "run_started" => self.push("You", field(row, "prompt")),
            "turn_started" => self.push("Turn", &row["turn"].to_string()),
            "assistant_delta" => self.delta(field(row, "delta")),
            "message_committed" if row["message"]["role"] == "assistant" => {
                let text = field(&row["message"], "text");
                if !self.streaming && !text.is_empty() {
                    self.push("Agent", text);
                }
                self.streaming = false;
            }
            "tool_started" => self.push(
                "Tool",
                &format!("{} · running", field(&row["call"], "name")),
            ),
            "tool_finished" => self.push("Tool", &tool_result(row)),
            "tool_rejected" => self.push(
                "Blocked",
                &format!("{} · {}", field(&row["call"], "name"), field(row, "code")),
            ),
            "runtime_error" => self.push("Error", field(row, "code")),
            "run_finished" => self.push("Run", field(&row["outcome"], "status")),
            "agent_acceptance" => self.acceptance(row),
            _ => {}
        }
    }

    fn acceptance(&mut self, row: &Value) {
        self.push("Gate", field(row, "status"));
        for criterion in row["criteria"].as_array().into_iter().flatten() {
            self.push(
                "Check",
                &format!(
                    "{} · {}",
                    field(criterion, "criterion"),
                    field(criterion, "status")
                ),
            );
        }
    }

    pub(super) fn render(&self, cols: usize) -> Vec<String> {
        let mut lines = vec![];
        if self.omitted {
            lines.push("  … transcript limited".into());
        }
        for (label, text) in &self.entries {
            let color = match *label {
                "Agent" => "1;36",
                "You" => "1;35",
                "Error" | "Blocked" => "1;31",
                "Gate" | "Tool" => "33",
                _ => "2",
            };
            let mut first = true;
            for line in text.split('\n') {
                for part in wrap(&safe(line), cols.saturating_sub(10)) {
                    let tag = if first { *label } else { "·" };
                    lines.push(format!("\x1b[{color}m{tag:>8}\x1b[0m  {part}"));
                    first = false;
                }
            }
        }
        lines
    }
}

fn tool_result(row: &Value) -> String {
    let name = field(row, "name");
    let exit = &row["process_exit"];
    let status = if row["is_error"] == true {
        "failed".to_owned()
    } else if let Some(code) = exit["code"].as_i64().or_else(|| exit["exit_code"].as_i64()) {
        format!("exit {code}")
    } else if exit["kind"] == "signaled" {
        "terminated by signal".to_owned()
    } else if name == "exec_command" {
        "finished · exit unknown".to_owned()
    } else {
        "finished".to_owned()
    };
    let suffix = if row["truncated"] == true {
        " · truncated"
    } else {
        ""
    };
    format!("{name} · {status}{suffix}")
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn stream_is_coalesced_and_tool_content_stays_hidden() {
        let mut trace = Trace::default();
        for row in [
            json!({"type":"assistant_delta","delta":"hello "}),
            json!({"type":"assistant_delta","delta":"世界"}),
            json!({"type":"message_committed","message":{"role":"assistant","text":"hello 世界"}}),
            json!({"type":"tool_started","call":{"name":"read_file","arguments":{"file":"hidden"}}}),
            json!({"type":"tool_finished","name":"read_file","output":"secret"}),
        ] {
            trace.event(&row);
        }
        let out = trace.render(80).join("\n");
        assert_eq!(out.matches("hello 世界").count(), 1);
        assert!(!out.contains("hidden") && !out.contains("secret"));
        assert!(out.contains("read_file · finished"));
    }
}
