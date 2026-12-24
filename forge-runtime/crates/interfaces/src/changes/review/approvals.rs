//! Local, explicit decisions over a sealed review pair. The request lives in
//! the checkpoint record so a crash cannot leave a second queue out of sync.
use super::{
    CapStdAgentWorkspace, Checkpoint, DRIFT, Proposal, RECONCILE, Result, Status, Store,
    fingerprint, lock, write_patch,
};
use crate::{
    args::Args,
    changes::{Approval, store::ReviewRequest},
    state_path::unix_time_millis,
};
use serde_json::{Value, json};

const UNAVAILABLE: &str = "approval_not_available";

pub(crate) fn execute_approval(
    args: &Args,
    command: &Approval,
    original: &CapStdAgentWorkspace,
) -> Result<Value> {
    let store = Store::existing(args, original)?;
    if let Approval::List { all } = command {
        return list(store.as_ref(), *all);
    }
    let store = store.ok_or(UNAVAILABLE)?;
    match command {
        Approval::List { .. } => unreachable!(),
        Approval::Show { id, patch } => show(&store, id, *patch),
        Approval::Request { id, digest }
        | Approval::Approve { id, digest }
        | Approval::Reject { id, digest } => {
            let _lock = lock(&store.root)?;
            let mut cp = store.load(id)?;
            store.verify()?;
            decide(&store, &mut cp, command, digest)
        }
    }
}

fn list(store: Option<&Store>, all: bool) -> Result<Value> {
    let mut rows = Vec::new();
    let mut truncated = false;
    if let Some(store) = store {
        let (ids, more) = store.ids()?;
        truncated = more;
        for id in ids {
            match store.load(&id) {
                Ok(cp)
                    if cp.record.review_request.is_some()
                        && (all || cp.record.status == Status::AwaitingApproval) =>
                {
                    rows.push(metadata(&cp)?);
                }
                Ok(_) => {}
                Err("checkpoint_busy") => rows.push(json!({"checkpoint_id":id,"status":"busy"})),
                Err(_) => rows.push(json!({"checkpoint_id":id,"status":"unavailable"})),
            }
        }
        store.verify()?;
    }
    rows.sort_by(|a, b| {
        let key = |row: &Value| row["requested_at_ms"].as_u64();
        key(b).cmp(&key(a)).then_with(|| {
            b["checkpoint_id"]
                .as_str()
                .cmp(&a["checkpoint_id"].as_str())
        })
    });
    Ok(json!({"type":"approval_list","checkpoints":rows,"truncated":truncated}))
}

// This projection deliberately omits the private workspace path, file names,
// patch and acceptance output. A decision acknowledges only this checkpoint.
fn metadata(cp: &Checkpoint) -> Result<Value> {
    let record = &cp.record;
    let request = record.review_request.as_ref().ok_or(UNAVAILABLE)?;
    let decision = match record.status {
        Status::AwaitingApproval => None,
        Status::Rejected => Some("rejected"),
        Status::Applying | Status::Applied | Status::Undoing | Status::Undone => Some("approved"),
        Status::Pending | Status::Discarded => return Err(UNAVAILABLE),
    };
    Ok(json!({
        "type": "approval",
        "checkpoint_id":record.id,
        "status":record.status,
        "created_at_ms":record.created_at_ms,
        "requested_at_ms":request.requested_at_ms,
        "decided_at_ms":request.decided_at_ms,
        "decision":decision,
        "run_id":record.run_id,
        "patch_sha256":record.patch_sha256,
    }))
}

fn show(store: &Store, id: &str, patch: bool) -> Result<Value> {
    let cp = store.load(id)?;
    let mut row = metadata(&cp)?;
    row["baseline_sha256"] = json!(cp.record.baseline);
    row["applied_sha256"] = json!(cp.record.applied_sha256);
    Proposal::open(&cp)?.details(&mut row, &cp, patch);
    store.verify()?;
    Ok(row)
}

enum Step {
    Submit,
    Apply,
    Reject,
    Replay,
}

fn step(cp: &Checkpoint, command: &Approval) -> Result<Step> {
    let prior = cp.record.review_request.is_some();
    match (cp.record.status, command) {
        (Status::Pending, Approval::Request { .. }) => Ok(Step::Submit),
        (Status::AwaitingApproval, Approval::Approve { .. }) => Ok(Step::Apply),
        (Status::AwaitingApproval, Approval::Reject { .. }) => Ok(Step::Reject),
        (Status::AwaitingApproval, Approval::Request { .. })
        | (Status::Applied, Approval::Approve { .. })
        | (Status::Rejected, Approval::Reject { .. })
            if prior =>
        {
            Ok(Step::Replay)
        }
        (Status::Applying | Status::Undoing, _) if prior => Err(RECONCILE),
        _ => Err(UNAVAILABLE),
    }
}

fn decide(store: &Store, cp: &mut Checkpoint, command: &Approval, digest: &str) -> Result<Value> {
    let step = step(cp, command)?;
    let mut proposal = Proposal::open(cp)?;
    if proposal.digest != digest {
        return Err("patch_confirmation_mismatch");
    }
    if proposal.patch.is_empty() {
        return Err("empty_patch");
    }
    store.verify()?;
    match step {
        Step::Replay => {}
        Step::Submit => {
            if fingerprint(&store.root)? != cp.record.baseline {
                return Err(DRIFT);
            }
            cp.record.review_request = Some(ReviewRequest {
                requested_at_ms: unix_time_millis(),
                decided_at_ms: None,
            });
            proposal.seal(cp, Status::AwaitingApproval)?;
        }
        Step::Apply | Step::Reject => {
            let request = cp.record.review_request.as_mut().ok_or(UNAVAILABLE)?;
            request.decided_at_ms = Some(unix_time_millis());
            if matches!(step, Step::Reject) {
                proposal.seal(cp, Status::Rejected)?;
            } else {
                // The approved decision is first persisted together with
                // Applying, after all preflight checks and before any write.
                write_patch(store, cp, &mut proposal, Status::Applying)?;
            }
        }
    }
    let mut receipt = metadata(cp)?;
    receipt["replayed"] = Value::Bool(matches!(step, Step::Replay));
    Ok(receipt)
}
