use crate::runtime_domain::{
    ToolExecutionFuture, ToolExecutionResult, ToolFuture,
    execution::fabric::{ExecutionEvidence, ToolInvocationRef, WorkspaceReadToolName},
};

pub(crate) fn attach(
    execution: ToolFuture<'_>,
    invocation: ToolInvocationRef,
    tool_name: WorkspaceReadToolName,
) -> ToolExecutionFuture<'_> {
    Box::pin(async move {
        let output = execution.await?;
        let evidence = ExecutionEvidence::local_workspace_read_v2(
            invocation,
            tool_name,
            &output.content,
            output.truncated,
        );
        Ok(ToolExecutionResult {
            output,
            execution_evidence: Some(evidence),
            process_exit: None,
        })
    })
}
