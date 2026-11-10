use std::{error::Error, io::Write, path::Path, process::ExitCode};

use crate::{
    args::Args,
    runtime_domain::{RunExecutionCheck, RunOutcome, RunRecoveryState},
};
use serde_json::{Value, json};

use super::{IntentRunService, RunService, load_setup, write_output};

pub(crate) async fn execute_run(
    args: &Args,
    intent_id: &str,
    owner: &Path,
    profile: &Path,
) -> ExitCode {
    match run(args, intent_id, owner, profile).await {
        Ok((output, code)) => match write_output(&output, args.json) {
            Ok(()) => code,
            Err(error) => failure(error.as_ref()),
        },
        Err(error) => failure(error.as_ref()),
    }
}

fn failure(error: &(dyn Error + 'static)) -> ExitCode {
    let detail = error
        .downcast_ref::<crate::runtime_application::RuntimeError>()
        .map_or_else(
            || crate::group_context_output::terminal_text(&error.to_string()),
            |runtime| runtime.code().to_owned(),
        );
    eprintln!("intent execution failed: {detail}");
    ExitCode::FAILURE
}

async fn run(
    args: &Args,
    intent_id: &str,
    owner: &Path,
    profile: &Path,
) -> Result<(Value, ExitCode), Box<dyn Error>> {
    let setup = load_setup(args, intent_id, owner, profile)?;
    let guard = setup.store.try_acquire_run_execution_guard()?;
    let service = IntentRunService::new(setup.store.clone());
    let prepared = service.prepare(&setup.request)?;
    let run_id = &prepared.result.run.run_id;
    let run_service = RunService::new(setup.store.clone());
    let inspection = run_service.inspect_run(run_id)?;
    if let RunRecoveryState::Terminal { outcome } = &inspection.recovery.state {
        if matches!(outcome, RunOutcome::Completed { .. }) {
            run_service.reconcile_completed_assistant(run_id)?;
        }
        return Ok(output(intent_id, run_id, outcome, true, false));
    }
    let check = service.execution_check(setup.request, run_id.clone())?;
    check.check()?;
    let result = crate::run_command::execute_intent_run(
        setup.store,
        guard,
        setup.workspace,
        inspection,
        check.clone(),
    )
    .await;
    let stopped = check.failure().is_some();
    let outcome = result?;
    Ok(output(intent_id, run_id, &outcome, false, stopped))
}

fn output(
    intent_id: &str,
    run_id: &str,
    outcome: &RunOutcome,
    replayed: bool,
    stopped_by_execution_check: bool,
) -> (Value, ExitCode) {
    let state = match outcome {
        RunOutcome::Completed { .. } => "completed",
        RunOutcome::Cancelled => "cancelled",
        RunOutcome::Failed { .. } => "failed",
        RunOutcome::LimitExceeded { .. } => "limit_exceeded",
    };
    let code = if stopped_by_execution_check || state == "failed" {
        ExitCode::FAILURE
    } else if state == "completed" {
        ExitCode::SUCCESS
    } else {
        ExitCode::from(2)
    };
    (
        json!({"v":1, "type":"intent_run_executed", "intent_id":intent_id,
        "run_id":run_id, "state":state,
        "disposition":if replayed { "replayed" } else { "executed" },
        "execution_check_performed":!replayed,
        "stopped_by_execution_check":stopped_by_execution_check}),
        code,
    )
}

pub(super) fn write_human(writer: &mut impl Write, output: &Value) -> Result<(), Box<dyn Error>> {
    writeln!(
        writer,
        "intent {}: {} (Run {}, {})",
        output["intent_id"], output["state"], output["run_id"], output["disposition"]
    )?;
    if output["stopped_by_execution_check"] == true {
        writeln!(
            writer,
            "Execution stopped because the current intent consent check failed."
        )?;
    }
    Ok(())
}
