use crate::runtime_domain::{
    ToolExecutionFuture, ToolExecutionResult, ToolFuture,
    execution::fabric::{ExecutionEvidence, ToolInvocationRef},
};

pub(crate) fn attach(
    execution: ToolFuture<'_>,
    invocation: ToolInvocationRef,
) -> ToolExecutionFuture<'_> {
    Box::pin(async move {
        let output = execution.await?;
        let evidence = ExecutionEvidence::local_workspace_edit_v2(
            invocation,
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
