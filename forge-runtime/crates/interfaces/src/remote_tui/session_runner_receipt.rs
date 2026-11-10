use std::io::Write;

use super::{
    RemoteClient, RemoteError,
    state::{TuiState, io_error},
};

/// Posts one bounded canonical receipt observation to the authenticated
/// session preview route after binding it to the selected Conversation/Run.
pub(super) async fn preview<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    argument: &str,
    writer: &mut W,
) -> Result<(), RemoteError> {
    let Some(request) = read_request(argument, writer)? else {
        return Ok(());
    };
    let (conversation_id, run_id) =
        match super::super::session_runner_receipt::conversation_and_run(&request) {
            Ok(ids) => ids,
            Err(error) => {
                writeln!(writer, "Session Runner receipt input failed: {error}")
                    .map_err(io_error)?;
                return Ok(());
            }
        };
    if state.selected_id.as_deref() != Some(conversation_id) {
        writeln!(
            writer,
            "Session Runner receipt preview requires the selected session to match conversation {conversation_id}."
        )
        .map_err(io_error)?;
        return Ok(());
    }
    if !super::commands::ensure_conversation_visible_to_client_instance(
        state,
        conversation_id,
        writer,
    )? {
        return Ok(());
    }
    post_and_render(client, state, &request, conversation_id, run_id, writer).await
}

/// Shows one bounded session-bound Runner receipt contract file locally.
/// Paths are required so interactive stdin remains available to the TUI.
pub(super) fn offline_preview<W: Write>(argument: &str, writer: &mut W) -> Result<(), RemoteError> {
    let Some(suffix) = argument.strip_prefix("--input") else {
        return usage(writer);
    };
    if !suffix.chars().next().is_some_and(char::is_whitespace) {
        return usage(writer);
    }
    let input = suffix.trim();
    if input.is_empty() || input == "-" {
        return usage(writer);
    }
    let command = crate::args::DeviceCommand::SessionRunnerReceiptPreview {
        input: input.to_owned(),
    };
    match crate::device::device_session_runner_receipt_command::execute(&command) {
        Ok(output) => {
            crate::device::device_session_runner_receipt_command::write_output(
                &output, false, writer,
            )
            .map_err(io_error)?;
        }
        Err(error) => {
            writeln!(writer, "Session Runner receipt preview failed: {error}").map_err(io_error)?;
        }
    }
    Ok(())
}

/// Shows one bounded session-bound Runner receipt history locally. The TUI
/// accepts paths only so its interactive stdin remains available for commands.
pub(super) fn offline_history_preview<W: Write>(
    argument: &str,
    writer: &mut W,
) -> Result<(), RemoteError> {
    let Some(suffix) = argument.strip_prefix("--input") else {
        return history_usage(writer);
    };
    if !suffix.chars().next().is_some_and(char::is_whitespace) {
        return history_usage(writer);
    }
    let input = suffix.trim();
    if input.is_empty() || input == "-" {
        return history_usage(writer);
    }
    let command = crate::args::DeviceCommand::SessionRunnerReceiptHistoryPreview {
        input: input.to_owned(),
    };
    match crate::device::device_session_runner_receipt_history_command::execute(&command) {
        Ok(output) => crate::device::device_session_runner_receipt_history_command::write_output(
            &output, false, writer,
        )
        .map_err(io_error)?,
        Err(error) => writeln!(
            writer,
            "Session Runner receipt history preview failed: {error}"
        )
        .map_err(io_error)?,
    }
    Ok(())
}

fn usage<W: Write>(writer: &mut W) -> Result<(), RemoteError> {
    writeln!(
        writer,
        "Use session-runner-receipt-preview --input FILE. The file is a caller-supplied offline declaration; '-' is reserved for the standalone CLI."
    )
    .map_err(io_error)
}

fn history_usage<W: Write>(writer: &mut W) -> Result<(), RemoteError> {
    writeln!(
        writer,
        "Use session-runner-receipt-history-offline-preview --input FILE. The file is a caller-supplied offline history; '-' is reserved for the standalone CLI."
    )
    .map_err(io_error)
}

fn write_remote_usage<W: Write>(writer: &mut W) -> Result<(), RemoteError> {
    writeln!(
        writer,
        "Use session-runner-receipt-preview --input FILE. The file is posted to the authenticated session preview route; '-' is reserved for the standalone CLI."
    )
    .map_err(io_error)
}

fn read_request<W: Write>(
    argument: &str,
    writer: &mut W,
) -> Result<Option<serde_json::Value>, RemoteError> {
    let Some(input) = argument.strip_prefix("--input") else {
        write_remote_usage(writer)?;
        return Ok(None);
    };
    if !input.chars().next().is_some_and(char::is_whitespace) {
        write_remote_usage(writer)?;
        return Ok(None);
    }
    let input = input.trim();
    if input.is_empty() || input == "-" {
        write_remote_usage(writer)?;
        return Ok(None);
    }
    let request = match super::super::session_runner_receipt::read_tui_request(input) {
        Ok(request) => request,
        Err(error) => {
            writeln!(writer, "Session Runner receipt input failed: {error}").map_err(io_error)?;
            return Ok(None);
        }
    };
    Ok(Some(request))
}

async fn post_and_render<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    request: &serde_json::Value,
    conversation_id: &str,
    run_id: &str,
    writer: &mut W,
) -> Result<(), RemoteError> {
    let response = match client
        .preview_session_runner_receipt_observation(conversation_id, run_id, request)
        .await
    {
        Ok(response) => response,
        Err(error) => {
            let cleared = super::clear_session_view_after_authorization_error(state, &error);
            writeln!(writer, "Session Runner receipt request failed: {error}").map_err(io_error)?;
            if cleared {
                writeln!(
                    writer,
                    "Local session view cleared after authorization failure."
                )
                .map_err(io_error)?;
            }
            return Ok(());
        }
    };
    match super::super::session_runner_receipt::validate_response(
        &response,
        request,
        conversation_id,
        run_id,
    ) {
        Ok(()) => super::super::session_runner_receipt::render_human(&response, writer)
            .map_err(io_error)?,
        Err(error) => {
            writeln!(
                writer,
                "Session Runner receipt response failed validation: {error}"
            )
            .map_err(io_error)?;
        }
    }
    Ok(())
}
