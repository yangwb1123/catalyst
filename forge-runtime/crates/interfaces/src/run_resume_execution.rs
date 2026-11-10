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
    let cancellation = Cancellation::default();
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
    match result {
        Ok(_) => reconcile_terminal_by_id(&prepared.store, run_id),
        Err(error) => {
            let _ = reconcile_terminal_by_id(&prepared.store, run_id);
            Err(Box::new(error))
        }
    }
}
