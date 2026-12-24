use std::{
    fs::File,
    time::{Duration, Instant},
};

use super::{
    CapStdAgentWorkspace, Gate, Inbox, Record, Request, Result, Root, Status, ToolInvocationRef,
    Value, unix_time_millis,
};
use crate::{
    agent_workspace::ExecCommandTool,
    runtime_domain::{
        AgentTool, Cancellation, TOOL_EFFECT_UNCERTAIN_CODE, ToolContext, ToolError,
        ToolExecutionFuture, ToolFuture, ToolSpec,
    },
};

pub(crate) struct Command {
    gate: Gate,
    workspace: Root,
    inner: ExecCommandTool,
}

impl Gate {
    pub(crate) fn tool(self, workspace: &CapStdAgentWorkspace) -> Command {
        Command {
            gate: self,
            workspace: Root::of(workspace),
            inner: workspace.exec_command_tool(),
        }
    }
}

impl AgentTool for Command {
    fn spec(&self) -> ToolSpec {
        let mut spec = self.inner.spec();
        spec.description.push_str(
            " Each invocation requires local human approval. Do not retry a rejected command.",
        );
        spec
    }
    fn execute(&self, _: Value, _: ToolContext) -> ToolFuture<'_> {
        Box::pin(async { Err(blocked("command_invocation_required")) })
    }
    fn execute_with_invocation_evidence(
        &self,
        arguments: Value,
        context: ToolContext,
        invocation: ToolInvocationRef,
    ) -> ToolExecutionFuture<'_> {
        Box::pin(async move {
            if context.cancellation.is_cancelled() {
                return Err(blocked("cancelled"));
            }
            let ticket = self.review(&arguments, invocation.clone())?;
            ticket.wait(&context.cancellation).await.map_err(blocked)?;
            let result = self
                .inner
                .execute_with_invocation_evidence(arguments, context, invocation)
                .await;
            let status = match &result {
                Ok(_) => Status::Finished,
                Err(err) if err.code == "cancelled" => Status::Cancelled,
                Err(err) if err.code == TOOL_EFFECT_UNCERTAIN_CODE => Status::Interrupted,
                Err(_) => Status::Failed,
            };
            // Preserve execution evidence even if writing the secondary receipt fails.
            // Once the live lock drops an unfinished claim reads as interrupted.
            let _ = ticket.finish(status).await;
            result
        })
    }
}

fn blocked(code: &'static str) -> ToolError {
    ToolError::new(code, "command was not executed")
}

impl Command {
    fn review(
        &self,
        arguments: &Value,
        invocation: ToolInvocationRef,
    ) -> std::result::Result<Ticket<'_>, ToolError> {
        let (program, argv, cwd, timeout_ms) = ExecCommandTool::approval_parameters(arguments)?;
        self.workspace.verify().map_err(blocked)?;
        let now = unix_time_millis();
        let wait = u64::from(self.gate.wait_ms);
        let request = Request {
            command_id: format!("cmd-{:032x}", rand::random::<u128>()),
            project: self.gate.inbox.project.clone(),
            workspace: self.workspace.clone(),
            invocation,
            program,
            argv,
            cwd,
            timeout_ms,
            created_at_ms: now,
            expires_at_ms: now.saturating_add(wait),
        };
        let deadline = Instant::now() + Duration::from_millis(wait);
        let ticket = Ticket::publish(&self.gate.inbox, request, deadline).map_err(blocked)?;
        if self.gate.human {
            eprintln!(
                "Waiting for command approval. Inspect with 'approvals command {}' in another terminal.",
                ticket.id
            );
        }
        Ok(ticket)
    }
}

struct Ticket<'a> {
    inbox: &'a Inbox,
    id: String,
    digest: String,
    deadline: Instant,
    _live: File,
}
impl<'a> Ticket<'a> {
    fn publish(inbox: &'a Inbox, request: Request, deadline: Instant) -> Result<Self> {
        let digest = request.digest()?;
        let id = request.command_id.clone();
        let record = Record {
            request,
            command_sha256: digest.clone(),
            status: Status::Pending,
            approved: None,
            decided_at_ms: None,
        };
        let live = inbox.publish(&record)?;
        Ok(Self {
            inbox,
            id,
            digest,
            deadline,
            _live: live,
        })
    }

    fn current(&self) -> Result<Record> {
        let record = self.inbox.read(&self.id)?;
        if record.command_sha256 != self.digest {
            return Err("command_digest_mismatch");
        }
        Ok(record)
    }

    async fn wait(&self, cancel: &Cancellation) -> Result<()> {
        loop {
            if self.claim(cancel).await? {
                return Ok(());
            }
            let remaining = self.deadline.saturating_duration_since(Instant::now());
            tokio::select! {
                ()=cancel.cancelled()=>{},
                ()=tokio::time::sleep(remaining.min(Duration::from_millis(80)))=>{},
            }
        }
    }

    async fn claim(&self, cancel: &Cancellation) -> Result<bool> {
        // Poll the atomically published snapshot without competing with a
        // reviewer. Only a transition needs a lock and a fresh validation.
        if !cancel.is_cancelled()
            && Instant::now() < self.deadline
            && self.current()?.status == Status::Pending
        {
            return Ok(false);
        }
        let _transaction = self.inbox.worker_transaction().await?;
        let mut record = self.current()?;
        if record.status == Status::Rejected {
            return Err("command_rejected");
        }
        if !matches!(
            record.status,
            Status::Pending | Status::Approved | Status::Expired
        ) {
            return Err("command_not_pending");
        }
        if record.status == Status::Approved {
            record.request.workspace.verify()?;
        }
        record.status = if cancel.is_cancelled() {
            Status::Cancelled
        } else if record.status == Status::Expired
            || Instant::now() >= self.deadline
            || record.request.expired(unix_time_millis())
        {
            Status::Expired
        } else if record.status == Status::Approved {
            Status::Executing
        } else {
            return Ok(false);
        };
        self.inbox.save(&record)?;
        match record.status {
            Status::Executing => Ok(true),
            Status::Cancelled => Err("cancelled"),
            _ => Err("command_approval_expired"),
        }
    }

    async fn finish(&self, status: Status) -> Result<()> {
        let _transaction = self.inbox.worker_transaction().await?;
        let mut record = self.current()?;
        if record.status != Status::Executing {
            return Err("command_not_claimed");
        }
        record.status = status;
        self.inbox.save(&record)
    }
}
