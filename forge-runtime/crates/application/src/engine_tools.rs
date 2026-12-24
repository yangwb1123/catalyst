use crate::runtime_domain::{Message, RuntimeEventKind, ToolCall, ToolExecutionResult, ToolOutput};

use crate::{
    RuntimeError, emitter::EventEmitter, output_limit::truncate_output, run_state::RunState,
};

pub(super) fn reject_calls(
    calls: &[ToolCall],
    code: &str,
    max_output_bytes: usize,
    state: &mut RunState,
    emitter: &mut EventEmitter<'_>,
) -> Result<(), RuntimeError> {
    reject_calls_with_message(
        calls,
        code,
        "tool call was not executed",
        max_output_bytes,
        state,
        emitter,
    )
}

pub(super) fn reject_calls_with_message(
    calls: &[ToolCall],
    code: &str,
    message: &str,
    max_output_bytes: usize,
    state: &mut RunState,
    emitter: &mut EventEmitter<'_>,
) -> Result<(), RuntimeError> {
    for call in calls {
        emitter.emit(RuntimeEventKind::ToolRejected {
            call: call.clone(),
            code: code.into(),
            message: message.into(),
        })?;
        let output = truncate_output(
            ToolOutput {
                content: format!("{code}: {message}"),
                truncated: false,
            },
            max_output_bytes,
        );
        commit_tool_message(
            call.clone(),
            output.content,
            true,
            output.truncated,
            state,
            emitter,
        )?;
    }
    Ok(())
}

pub(super) fn commit_tool_result(
    call: ToolCall,
    result: Result<ToolExecutionResult, (String, String)>,
    max_output_bytes: usize,
    state: &mut RunState,
    emitter: &mut EventEmitter<'_>,
) -> Result<(), RuntimeError> {
    let (output, is_error, execution_evidence, process_exit) = match result {
        Ok(result) => (
            result.output,
            false,
            result.execution_evidence,
            result.process_exit,
        ),
        Err((code, message)) => (
            ToolOutput {
                content: format!("{code}: {message}"),
                truncated: false,
            },
            true,
            None,
            None,
        ),
    };
    let output = truncate_output(output, max_output_bytes);
    emitter.emit(RuntimeEventKind::ToolFinished {
        call_id: call.id.clone(),
        name: call.name.clone(),
        output: output.content.clone(),
        is_error,
        truncated: output.truncated,
        execution_evidence,
        process_exit,
    })?;
    commit_tool_message(
        call,
        output.content,
        is_error,
        output.truncated,
        state,
        emitter,
    )
}

fn commit_tool_message(
    call: ToolCall,
    output: String,
    is_error: bool,
    truncated: bool,
    state: &mut RunState,
    emitter: &mut EventEmitter<'_>,
) -> Result<(), RuntimeError> {
    let message = Message::Tool {
        call_id: call.id,
        name: call.name,
        output,
        is_error,
        truncated,
    };
    state.messages.push(message.clone());
    emitter.emit(RuntimeEventKind::MessageCommitted { message })
}
