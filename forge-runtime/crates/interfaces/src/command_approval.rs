//! Only the foreground tool invocation holding a live ticket consumes approval.
mod store;
mod tool;

use crate::{
    agent_workspace::CapStdAgentWorkspace,
    args::Args,
    runtime_domain::{WorkspaceIdentity, execution::fabric::ToolInvocationRef},
    state_path::unix_time_millis,
};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use std::path::PathBuf;
use store::Inbox;

type Result<T> = std::result::Result<T, &'static str>;
const INVALID: &str = "invalid_command_record";
const MISSING: &str = "command_not_found";

#[derive(Debug, Clone, Eq, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct Root {
    path: PathBuf,
    identity: WorkspaceIdentity,
}
impl Root {
    fn of(root: &CapStdAgentWorkspace) -> Self {
        Self {
            path: root.canonical_path().to_owned(),
            identity: root.workspace_identity().clone(),
        }
    }
    fn verify(&self) -> Result<()> {
        let changed = "command_workspace_changed";
        let current = CapStdAgentWorkspace::open_selected(&self.path).map_err(|_| changed)?;
        if Self::of(&current) != *self {
            return Err(changed);
        }
        Ok(())
    }
}

pub(crate) struct Gate {
    inbox: Inbox,
    wait_ms: u32,
    human: bool,
}
impl Gate {
    pub(crate) fn new(args: &Args, original: &CapStdAgentWorkspace, wait_ms: u32) -> Result<Self> {
        Ok(Self {
            inbox: Inbox::new(args, original)?,
            wait_ms,
            human: !args.json,
        })
    }
}

#[derive(Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct Request {
    command_id: String,
    project: Root,
    workspace: Root,
    invocation: ToolInvocationRef,
    program: String,
    argv: Vec<String>,
    cwd: String,
    timeout_ms: u64,
    created_at_ms: u64,
    expires_at_ms: u64,
}
impl Request {
    fn digest(&self) -> Result<String> {
        let bytes =
            serde_json::to_vec(&("forge.command-approval.v1", self)).map_err(|_| INVALID)?;
        if bytes.len() > 32 * 1024 || self.invocation.tool_call_id.len() > 1024 {
            return Err("command_review_too_large");
        }
        Ok(format!("{:x}", Sha256::digest(bytes)))
    }
    fn expired(&self, now: u64) -> bool {
        now < self.created_at_ms || now >= self.expires_at_ms
    }
}

#[derive(Clone, Copy, Eq, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
enum Status {
    Pending,
    Approved,
    Rejected,
    Executing,
    Finished,
    Failed,
    Cancelled,
    Expired,
    Interrupted,
}
#[derive(Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct Record {
    request: Request,
    command_sha256: String,
    status: Status,
    approved: Option<bool>,
    decided_at_ms: Option<u64>,
}
impl Record {
    fn validate(&self, project: &Root, id: &str) -> Result<()> {
        let req = &self.request;
        let consent_ok = match self.status {
            Status::Pending => self.approved.is_none(),
            Status::Rejected => self.approved == Some(false),
            Status::Approved | Status::Executing | Status::Finished | Status::Failed => {
                self.approved == Some(true)
            }
            Status::Expired | Status::Cancelled | Status::Interrupted => {
                self.approved != Some(false)
            }
        };
        if req.project != *project
            || req.command_id != id
            || req.digest()? != self.command_sha256
            || !consent_ok
            || self.approved.is_some() != self.decided_at_ms.is_some()
            || self.decided_at_ms.is_some_and(|t| req.expired(t))
            || !(1..=3_600_000).contains(&req.expires_at_ms.saturating_sub(req.created_at_ms))
        {
            return Err(INVALID);
        }
        Ok(())
    }
    fn metadata(&self) -> Value {
        let req = &self.request;
        json!({
           "command_id":req.command_id,"status":self.status,"command_sha256":self.command_sha256,
           "run_id":req.invocation.run_id,"tool_started_sequence":req.invocation.tool_started_sequence,
           "created_at_ms":req.created_at_ms,"expires_at_ms":req.expires_at_ms,
           "approved":self.approved,"decided_at_ms":self.decided_at_ms,
        })
    }
    fn detail(&self) -> Value {
        let mut value = self.metadata();
        let req = &self.request;
        value["type"] = json!("command_approval");
        value["workspace"] = json!(req.workspace.path);
        value["tool_call_id"] = json!(req.invocation.tool_call_id);
        value["program"] = json!(req.program);
        value["argv"] = json!(req.argv);
        value["cwd"] = json!(req.cwd);
        value["timeout_ms"] = json!(req.timeout_ms);
        value
    }
    fn decide(&mut self, approve: bool) -> Result<Value> {
        let replayed = self.approved.is_some();
        if let Some(prior) = self.approved {
            if prior != approve {
                return Err("command_decision_conflict");
            }
        } else {
            self.request.workspace.verify()?;
            let now = unix_time_millis();
            if self.status != Status::Pending || self.request.expired(now) {
                return Err("command_not_pending");
            }
            self.approved = Some(approve);
            self.decided_at_ms = Some(now);
        }
        let mut receipt = self.metadata();
        receipt["type"] = json!("command_decision");
        receipt["status"] = json!(if approve {
            Status::Approved
        } else {
            Status::Rejected
        });
        receipt["replayed"] = json!(replayed);
        Ok(receipt)
    }
}

pub(crate) fn list(args: &Args, original: &CapStdAgentWorkspace, all: bool) -> Result<Value> {
    let (commands, truncated) = Inbox::new(args, original)?.list(all)?;
    Ok(json!({"type":"command_list","commands":commands,"truncated":truncated}))
}
pub(crate) fn show(args: &Args, original: &CapStdAgentWorkspace, id: &str) -> Result<Value> {
    Ok(Inbox::new(args, original)?.read(id)?.detail())
}
pub(crate) fn decide(
    args: &Args,
    original: &CapStdAgentWorkspace,
    id: &str,
    digest: &str,
    approve: bool,
) -> Result<Value> {
    let inbox = Inbox::new(args, original)?;
    let _transaction = inbox.transaction()?;
    let mut current = inbox.read(id)?;
    if current.command_sha256 != digest {
        return Err("command_digest_mismatch");
    }
    let receipt = current.decide(approve)?;
    if current.status == Status::Pending {
        current.status = if approve {
            Status::Approved
        } else {
            Status::Rejected
        };
        inbox.save(&current)?;
    }
    Ok(receipt)
}
