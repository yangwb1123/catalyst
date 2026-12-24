use super::{Action, CHANGED, Result, Value, field, quote, wrap};
use crate::changes::{CommandReview, is_hex};
use serde::Deserialize;

const INCOMPLETE: &str = "Incomplete command preview · inspect with approvals command";
const MAX_PREVIEW_BYTES: usize = 1024 * 1024;

#[derive(Deserialize, PartialEq)]
pub(super) struct Meta {
    pub(super) command_id: String,
    pub(super) command_sha256: String,
    pub(super) run_id: String,
    pub(super) tool_started_sequence: u64,
    pub(super) expires_at_ms: u64,
    created_at_ms: u64,
    status: String,
}

impl Meta {
    pub(super) fn valid(&self) -> bool {
        CommandReview::valid_id(&self.command_id)
            && is_hex(&self.command_sha256, 64)
            && !self.run_id.is_empty()
            && self.expires_at_ms > self.created_at_ms
            && self.status == "pending"
    }

    pub(super) fn pending(&self) -> bool {
        self.valid()
            && (self.created_at_ms..self.expires_at_ms)
                .contains(&crate::state_path::unix_time_millis())
    }
}

#[derive(Deserialize)]
struct Request {
    #[serde(rename = "type")]
    kind: String,
    #[serde(flatten)]
    meta: Meta,
    program: String,
    argv: Vec<String>,
    cwd: String,
    workspace: String,
    tool_call_id: String,
    timeout_ms: u64,
    #[serde(default)]
    truncated: bool,
}

pub(in crate::local_tui) struct Preview {
    pub(super) meta: Meta,
    rows: Vec<String>,
    width: usize,
    wrapped: Vec<String>,
}

impl Preview {
    pub(super) fn new(data: Value, selected: &Meta) -> Result<Self> {
        let request: Request = serde_json::from_value(data).map_err(|_| INCOMPLETE)?;
        if request.kind != "command_approval"
            || request.truncated
            || request.program.is_empty()
            || request.workspace.is_empty()
            || request.cwd.is_empty()
            || request.timeout_ms == 0
        {
            return Err(INCOMPLETE);
        }
        if &request.meta != selected || !request.meta.pending() {
            return Err(CHANGED);
        }
        Ok(Self {
            rows: request.rows()?,
            meta: request.meta,
            width: 0,
            wrapped: Vec::new(),
        })
    }

    pub(in crate::local_tui) fn lines(&mut self, w: usize) -> &[String] {
        if self.width != w {
            self.width = w;
            self.wrapped.clear();
            // Continuations stay visibly distinct from the start of a new
            // argument, even if the value itself contains a fake field name.
            for row in &self.rows {
                if row.len() <= w {
                    self.wrapped.push(row.clone());
                    continue;
                }
                let mut parts = wrap(row, w - 4).into_iter().peekable();
                let mut prefix = "";
                while let Some(part) = parts.next() {
                    let suffix = if parts.peek().is_some() { "↪" } else { "" };
                    self.wrapped.push(format!("{prefix}{part}{suffix}"));
                    prefix = "  │";
                }
            }
        }
        &self.wrapped
    }

    pub(in crate::local_tui) fn confirmation(&self) -> [String; 2] {
        [
            format!(" {} · SHA-256", self.meta.command_id),
            self.meta.command_sha256.clone(),
        ]
    }

    pub(super) fn receipt(&self, action: Action, data: &Value) -> Result<&'static str> {
        if data["type"] != "command_decision"
            || data["command_id"] != self.meta.command_id
            || data["command_sha256"] != self.meta.command_sha256
            || data["run_id"] != self.meta.run_id
            || data["tool_started_sequence"] != self.meta.tool_started_sequence
        {
            return Err(CHANGED);
        }
        match (action, field(data, "status"), data["replayed"].as_bool()) {
            (Action::ApproveCommand, "approved", Some(false)) => {
                Ok("Command approved · check the agent for execution results")
            }
            (Action::RejectCommand, "rejected", Some(false)) => Ok("Command rejected"),
            (Action::ApproveCommand, "approved", Some(true)) => Ok("Command already approved"),
            (Action::RejectCommand, "rejected", Some(true)) => Ok("Command already rejected"),
            _ => Err("Check current command status · g Refresh"),
        }
    }
}

impl Request {
    fn rows(&self) -> Result<Vec<String>> {
        let mut rows = vec![
            format!("program  {}", quote(&self.program)),
            format!("argv     {} arguments", self.argv.len()),
        ];
        let mut used = 0;
        for (i, arg) in self.argv.iter().enumerate() {
            if arg.len() > MAX_PREVIEW_BYTES {
                return Err(INCOMPLETE);
            }
            let row = format!("argv[{i}]  {}", quote(arg));
            used += row.len();
            if used > MAX_PREVIEW_BYTES {
                return Err(INCOMPLETE);
            }
            rows.push(row);
        }
        rows.extend([
            format!("cwd      {}", quote(&self.cwd)),
            format!("workspace  {}", quote(&self.workspace)),
            format!("timeout_ms  {}", self.timeout_ms),
            format!("run_id   {}", quote(&self.meta.run_id)),
            format!("tool_call_id  {}", quote(&self.tool_call_id)),
            format!("tool_started_sequence  {}", self.meta.tool_started_sequence),
            format!("expires_at_ms  {}", self.meta.expires_at_ms),
            format!("command_id  {}", self.meta.command_id),
            "Command SHA-256".into(),
            self.meta.command_sha256.clone(),
        ]);
        if rows.iter().map(String::len).sum::<usize>() > MAX_PREVIEW_BYTES {
            return Err(INCOMPLETE);
        }
        Ok(rows)
    }
}
