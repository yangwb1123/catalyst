use crate::runtime_domain::{
    Cancellation, Capability, RunRequest, RuntimeEventKind, TOOL_EFFECT_UNCERTAIN_CODE, ToolCall,
    ToolContext, ToolExecutionResult, WorkspaceReadCapability,
    execution::fabric::ToolInvocationRef,
};

use super::{AgentRuntime, RuntimeError, commit_tool_result, reject_calls};
use crate::{emitter::EventEmitter, run_state::RunState};

impl AgentRuntime {
    pub(super) fn execution_cancelled(&self, cancellation: &Cancellation) -> bool {
        if cancellation.is_cancelled() {
            return true;
        }
        if self
            .execution_check
            .as_ref()
            .is_some_and(|check| check.check().is_err())
        {
            cancellation.cancel();
        }
        cancellation.is_cancelled()
    }

    pub(super) async fn execute_calls(
        &self,
        request: &RunRequest,
        workspace: &WorkspaceReadCapability,
        cancellation: &Cancellation,
        calls: Vec<ToolCall>,
        state: &mut RunState,
        emitter: &mut EventEmitter<'_>,
    ) -> Result<bool, RuntimeError> {
        let mut calls = calls.into_iter();
        while let Some(call) = calls.next() {
            if self.execution_cancelled(cancellation) {
                Self::reject_cancelled(request, call, calls, state, emitter)?;
                return Ok(true);
            }
            let tool_started_sequence = emitter.next_sequence();
            emitter.emit(RuntimeEventKind::ToolStarted { call: call.clone() })?;
            let result = self
                .execute_call(
                    request,
                    workspace,
                    cancellation,
                    &call,
                    tool_started_sequence,
                )
                .await;
            if let Err((code, message)) = &result
                && code == TOOL_EFFECT_UNCERTAIN_CODE
            {
                return Err(RuntimeError::ToolEffectUncertain {
                    name: call.name,
                    message: message.clone(),
                });
            }
            commit_tool_result(
                call,
                result,
                request.limits.max_tool_output_bytes,
                state,
                emitter,
            )?;
        }
        Ok(cancellation.is_cancelled())
    }

    fn reject_cancelled(
        request: &RunRequest,
        call: ToolCall,
        remaining: impl Iterator<Item = ToolCall>,
        state: &mut RunState,
        emitter: &mut EventEmitter<'_>,
    ) -> Result<(), RuntimeError> {
        let rejected: Vec<_> = std::iter::once(call).chain(remaining).collect();
        reject_calls(
            &rejected,
            "cancelled",
            request.limits.max_tool_output_bytes,
            state,
            emitter,
        )
    }

    async fn execute_call(
        &self,
        request: &RunRequest,
        workspace: &WorkspaceReadCapability,
        cancellation: &Cancellation,
        call: &ToolCall,
        tool_started_sequence: u64,
    ) -> Result<ToolExecutionResult, (String, String)> {
        let tool = self.tools.get(&call.name).ok_or_else(|| {
            (
                "unknown_tool".into(),
                format!("unknown tool '{}'", call.name),
            )
        })?;
        let spec = tool.spec();
        Self::validate_tool_capability(request, &spec)?;
        let context = ToolContext {
            workspace: workspace.clone(),
            cancellation: cancellation.clone(),
            max_output_bytes: request.limits.max_tool_output_bytes,
        };
        let execution = tool.execute_with_invocation_evidence(
            call.arguments.clone(),
            context,
            ToolInvocationRef {
                session_id: request.session_id.clone(),
                run_id: request.run_id.clone(),
                tool_call_id: call.id.clone(),
                tool_started_sequence,
            },
        );
        // Effectful work must observe cancellation and finish cleanup before
        // the journal can record ToolFinished and the terminal RunFinished.
        if spec.capability != Capability::WorkspaceRead {
            return execution.await.map_err(|error| (error.code, error.message));
        }
        let cancelled = Box::pin(cancellation.cancelled());
        match futures_util::future::select(execution, cancelled).await {
            futures_util::future::Either::Left((result, _)) => {
                result.map_err(|error| (error.code, error.message))
            }
            futures_util::future::Either::Right(((), _)) => Err((
                "cancelled".into(),
                "run cancelled during tool execution".into(),
            )),
        }
    }

    fn validate_tool_capability(
        request: &RunRequest,
        spec: &crate::runtime_domain::ToolSpec,
    ) -> Result<(), (String, String)> {
        if request.allowed_capabilities.contains(&spec.capability) {
            return Ok(());
        }
        Err((
            "capability_denied".into(),
            format!("capability {:?} was not granted", spec.capability),
        ))
    }
}
