use crate::RuntimeError;
use crate::runtime_domain::{RunInspection, RunOutcome, RunRecoveryState, RunResumePoint};

use super::next_resume_sequence;

pub(super) fn resume_position(
    inspection: &RunInspection,
) -> Result<(RunResumePoint, u64), RuntimeError> {
    let point = inspection
        .resume_point()
        .map_err(|error| RuntimeError::Protocol(format!("invalid resume prefix: {error}")))?;
    Ok((point, next_resume_sequence(inspection)?))
}

pub(super) fn reject_unsafe_resume_point(point: &RunResumePoint) -> Result<(), RuntimeError> {
    if let RunResumePoint::PendingTool { call } = point {
        return Err(RuntimeError::ResumePendingTool {
            name: call.name.clone(),
        });
    }
    Ok(())
}

pub(super) fn finish_resume_terminal(
    point: &RunResumePoint,
    recovery: &RunRecoveryState,
) -> Result<Option<RunOutcome>, RuntimeError> {
    let RunResumePoint::Finish { outcome } = point else {
        return Ok(None);
    };
    if matches!(recovery, RunRecoveryState::Terminal { .. }) {
        return Err(RuntimeError::Protocol(
            "Run is already terminal; resume is not applicable".into(),
        ));
    }
    Ok(Some(outcome.clone()))
}
