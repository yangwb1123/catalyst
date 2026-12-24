use std::{error::Error, io};

use crate::runtime_domain::EventSink;
use forge_runtime_infrastructure::{DurableFirstEventSink, JsonlEventSink};

use super::{
    Cancellation, HumanEventSink, PreparedResume, RunOutcome, cancellation_listener,
    reconcile_terminal_by_id,
};

pub(super) enum ResumeOutput {
    Human,
    JsonLines,
    Silent,
}

pub(super) async fn execute_resume(
    prepared: PreparedResume,
    run_id: &str,
    output: ResumeOutput,
) -> Result<RunOutcome, Box<dyn Error>> {
    let store = prepared.store.clone();
    execute_resume_with_cancellation(prepared, output, Cancellation::default(), || {
        reconcile_terminal_by_id(&store, run_id)
    })
    .await
}

pub(super) async fn execute_resume_with_cancellation(
    prepared: PreparedResume,
    output: ResumeOutput,
    cancellation: Cancellation,
    reconcile: impl FnOnce() -> Result<RunOutcome, Box<dyn Error>>,
) -> Result<RunOutcome, Box<dyn Error>> {
    let listener = cancellation_listener(cancellation.clone());
    let stdout = io::stdout();
    let mut downstream: Box<dyn EventSink> = match output {
        ResumeOutput::Human => Box::new(HumanEventSink::new(stdout.lock())),
        ResumeOutput::JsonLines => Box::new(JsonlEventSink::new(stdout.lock())),
        ResumeOutput::Silent => Box::new(JsonlEventSink::new(io::sink())),
    };
    let mut sink = DurableFirstEventSink::new(prepared.store.as_ref(), downstream.as_mut());
    let result = prepared
        .runtime
        .resume_with_inspection(
            prepared.request,
            prepared.inspection,
            prepared.history,
            cancellation,
            &mut sink,
        )
        .await;
    listener.abort();
    // An error can arrive after the terminal event commits. Both outcomes
    // must use the caller's writeback policy while we still hold the guard.
    let durable = reconcile();
    result?;
    durable
}
