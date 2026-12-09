use std::{error::Error, io::Write};

use serde_json::Value;

pub(super) fn write_human(
    writer: &mut impl Write,
    explanation: &Value,
) -> Result<(), Box<dyn Error>> {
    let intent = &explanation["intent"];
    writeln!(
        writer,
        "intent {}: {} (Run {})",
        intent["admission"]["intent_id"], explanation["diagnosis"], intent["run"]["run_id"]
    )?;
    let description = match explanation["diagnosis"].as_str() {
        Some("unprepared") => {
            "No bound Run is recorded. Execution requires the exact profile and current checks."
        }
        Some("cancelled") => {
            "Local cancellation is recorded. Inspection does not restart this intent."
        }
        Some("seed_only") => {
            "Only the initial seed is recorded. execute-intent rechecks the exact profile and current consent."
        }
        Some("recovery_required") => {
            "The journal has advanced. Inspect the Run before choosing an explicit recovery action."
        }
        Some("pending_tool_effect") => {
            "A tool call has no durable completion. Inspect the Run before repeating any work."
        }
        Some("terminal") => {
            "The Run is terminal. This inspection did not execute it or reconcile Conversation writeback."
        }
        _ => return Err("unsupported local intent diagnosis".into()),
    };
    writeln!(writer, "{description}")?;
    if !intent["run"].is_null() {
        writeln!(
            writer,
            "Inspect journal recovery: run explain RUN_ID (use the Run ID above)."
        )?;
    }
    writeln!(
        writer,
        "Snapshot observation only; current consent and worker activity were not checked."
    )?;
    Ok(())
}
