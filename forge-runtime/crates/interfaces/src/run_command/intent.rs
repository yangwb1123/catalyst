use std::{error::Error, path::PathBuf, sync::Arc};

use crate::runtime_domain::{RunExecutionCheck, RunResumePoint};

use super::{
    ResumeOutput, ResumePreparation, RunExecutionGuard, RunInspection, RunOutcome, SqliteHubStore,
    execute_resume, resume_setup,
};

/// Consumes the caller's execution guard; never reacquires it between preparation
/// and execution. Only the canonical unexecuted seed may enter this path.
pub(crate) async fn execute_intent_run(
    store: Arc<SqliteHubStore>,
    guard: RunExecutionGuard,
    workspace: PathBuf,
    inspection: RunInspection,
    check: Arc<dyn RunExecutionCheck>,
) -> Result<RunOutcome, Box<dyn Error>> {
    if inspection.events.len() != 2
        || !matches!(
            inspection.resume_point(),
            Ok(RunResumePoint::StartTurn { turn: 1 })
        )
    {
        return Err("execute-intent refuses to replay a Run that has already advanced".into());
    }
    let run_id = inspection.run.run_id.clone();
    let prepared = resume_setup::from_inspection(store, guard, workspace, inspection, Some(check))?;
    let ResumePreparation::Execute(prepared) = prepared else {
        return Err("execute-intent requires an unexecuted Run".into());
    };
    execute_resume(*prepared, &run_id, ResumeOutput::Silent).await
}
