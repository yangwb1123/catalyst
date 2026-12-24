use super::{
    Action, CapStdAgentWorkspace, Command, ReviewError,
    directories::Parents,
    files::{Side, Tree},
    git,
    store::{Checkpoint, Record, Result, Status, Store, lock, mkdir},
};
use crate::{
    agent_acceptance::{Receipt, Status as Acceptance},
    agent_candidate::{fingerprint, snapshot},
    args::Args,
    state_path::unix_time_millis,
};
use base64::{Engine, engine::general_purpose::STANDARD};
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use std::{
    fs,
    path::{Path, PathBuf},
};

pub(super) mod approvals;

const CORRUPT: &str = "checkpoint_content_changed";
const RECONCILE: &str = "inspect_checkpoint_and_project_before_recovery";
const DRIFT: &str = "project_changed_since_checkpoint";

pub(crate) struct Review {
    workspace: CapStdAgentWorkspace,
    checkpoint: Checkpoint,
}

impl Review {
    pub(super) fn create(args: &Args, original: &CapStdAgentWorkspace) -> Result<Self> {
        let store = Store::open(args, original)?;
        let _lock = lock(&store.root)?;
        let id = format!("cp-{:032x}", rand::random::<u128>());
        let mut temp = Temporary::create(store.folder.join(&id))?;
        let work = temp.path.join("work");
        let before = temp.path.join("before");
        mkdir(&work)?;
        mkdir(&before)?;
        let baseline = snapshot(&store.root, &work)?;
        git::initialize(&work)?;
        let workspace = CapStdAgentWorkspace::open_selected(&work).map_err(|_| CORRUPT)?;
        if workspace.canonical_path() != work || work.to_str().is_none() {
            return Err(CORRUPT);
        }
        let saved = snapshot(&store.root, &before)?;
        store.verify()?;
        if saved != baseline || fingerprint(&store.root)? != baseline {
            return Err(DRIFT);
        }
        let record = Record {
            id,
            project: store.key,
            identity: store.identity,
            work_identity: workspace.workspace_identity().clone(),
            baseline,
            original_files: Tree::read(&before)?.hash(),
            run_id: None,
            acceptance: None,
            candidate_sha256: None,
            pinned_before: None,
            existing_parents: None,
            status: Status::Pending,
            patch_sha256: None,
            proposed_files: None,
            applied_sha256: None,
            created_at_ms: unix_time_millis(),
            review_request: None,
        };
        let checkpoint = Checkpoint::create(temp.path.clone(), record)?;
        temp.keep = true;
        Ok(Self {
            workspace,
            checkpoint,
        })
    }

    // Keep the checkpoint locked while a child CLI resumes the associated
    // private Run. Its original identity and journal are checked again there.
    pub(crate) fn for_run(args: &Args, id: &str, run_id: &str, resuming: bool) -> Result<Self> {
        let root = args.project.as_deref().ok_or("project_required")?;
        let original =
            CapStdAgentWorkspace::open_selected(root).map_err(|_| "project_unavailable")?;
        let checkpoint = Store::open(args, &original)?.load(id)?;
        if checkpoint.record.run_id.as_deref() != Some(run_id)
            || (resuming && checkpoint.record.status != Status::Pending)
        {
            return Err("checkpoint_run_not_available");
        }
        let workspace = checked_work(&checkpoint)?;
        Ok(Self {
            workspace,
            checkpoint,
        })
    }

    pub(crate) fn workspace(&self) -> CapStdAgentWorkspace {
        self.workspace.clone()
    }
    pub(super) fn info(&self) -> Value {
        info(&self.checkpoint)
    }
    pub(crate) fn record_acceptance(
        &mut self,
        receipt: Receipt,
    ) -> std::result::Result<(), ReviewError> {
        self.checkpoint.record.acceptance = Some(receipt);
        self.checkpoint.save().map_err(ReviewError)
    }
    pub(crate) fn bind(&mut self, run_id: &str) -> std::result::Result<(), ReviewError> {
        self.checkpoint.record.run_id = Some(run_id.to_owned());
        self.checkpoint.save().map_err(ReviewError)
    }
}

// Only remove a temporary directory we created. A sealed before/after pair
// remains available even if application or the final receipt is interrupted.
struct Temporary {
    path: PathBuf,
    keep: bool,
}

impl Temporary {
    fn create(path: PathBuf) -> Result<Self> {
        mkdir(&path)?;
        Ok(Self { path, keep: false })
    }
}
impl Drop for Temporary {
    fn drop(&mut self) {
        if !self.keep {
            let _ = fs::remove_dir_all(&self.path);
        }
    }
}

fn info(c: &Checkpoint) -> Value {
    json!({
        "type":"checkpoint",
        "checkpoint_id":c.record.id,
        "status":c.record.status,
        "created_at_ms":c.record.created_at_ms,
        "workspace":c.dir.join("work"),
        "run_id":c.record.run_id,
        "baseline_sha256":c.record.baseline,
        "patch_sha256":c.record.patch_sha256,
        "applied_sha256":c.record.applied_sha256,
    })
}

pub(super) fn execute(args: &Args, command: &Command) -> Result<Value> {
    let root = args.project.as_deref().ok_or("project_required")?;
    let original = CapStdAgentWorkspace::open_selected(root).map_err(|_| "project_unavailable")?;
    if *command == Command::Start {
        return Ok(Review::create(args, &original)?.info());
    }
    if let Command::Approval(action) = command {
        return approvals::execute_approval(args, action, &original);
    }
    if let Command::InvocationApproval(action) = command {
        return action.execute(args, &original);
    }
    let store = Store::open(args, &original)?;
    match command {
        Command::Start | Command::Approval(_) | Command::InvocationApproval(_) => unreachable!(),
        Command::List => list(&store),
        Command::Show { id, patch } => {
            let cp = store.load(id)?;
            let proposal = Proposal::open(&cp)?;
            Ok(proposal.summary(&cp, *patch))
        }
        Command::Decide { id, action, digest } => {
            let _lock = lock(&store.root)?;
            let mut cp = store.load(id)?;
            decide(&store, &mut cp, *action, digest)
        }
    }
}

fn list(store: &Store) -> Result<Value> {
    let mut rows = Vec::new();
    let (ids, truncated) = store.ids()?;
    for id in ids {
        match store.load(&id) {
            Ok(cp) => rows.push(info(&cp)),
            Err("checkpoint_busy") => rows.push(json!({"checkpoint_id":id,"status":"busy"})),
            Err(_) => rows.push(json!({"checkpoint_id":id,"status":"unavailable"})),
        }
    }
    rows.sort_by_key(|row| std::cmp::Reverse(row["created_at_ms"].as_u64()));
    Ok(json!({"type":"checkpoint_list","checkpoints":rows,"truncated":truncated}))
}

struct Proposal {
    before: Tree,
    after: Tree,
    digest: String,
    candidate: String,
    patch: Vec<u8>,
    pending: Option<Temporary>,
}

fn checked_work(cp: &Checkpoint) -> Result<CapStdAgentWorkspace> {
    let work = cp.dir.join("work");
    let selected = CapStdAgentWorkspace::open_selected(&work).map_err(|_| CORRUPT)?;
    if selected.canonical_path() != work
        || selected.workspace_identity() != &cp.record.work_identity
    {
        return Err(CORRUPT);
    }
    if !work
        .join(".git")
        .symlink_metadata()
        .is_ok_and(|m| m.is_dir())
    {
        return Err(CORRUPT);
    }
    Ok(selected)
}

fn observe_work(cp: &Checkpoint, dest: &Path) -> Result<String> {
    let selected = checked_work(cp)?;
    let work = selected.canonical_path();
    let candidate = snapshot(work, dest)?;
    if candidate != fingerprint(work)? {
        return Err("review_workspace_changed");
    }
    Ok(candidate)
}

impl Proposal {
    fn open(cp: &Checkpoint) -> Result<Self> {
        let before = Tree::read(&cp.dir.join("before"))?;
        if before.hash() != cp.record.original_files {
            return Err(CORRUPT);
        }
        let destination = cp.dir.join("after");
        let (pending, candidate) = if cp.record.status == Status::Pending {
            // Only pending records can own a disposable snapshot. Keep a
            // leftover from an interrupted observation out of the new pair.
            if destination.symlink_metadata().is_ok() {
                let orphan = cp
                    .dir
                    .join(format!("interrupted-{:032x}", rand::random::<u128>()));
                fs::rename(&destination, orphan).map_err(|_| CORRUPT)?;
            }
            let temp = Temporary::create(destination.clone())?;
            let candidate = observe_work(cp, &destination)?;
            (Some(temp), candidate)
        } else {
            (None, cp.record.candidate_sha256.clone().ok_or(CORRUPT)?)
        };
        let after = Tree::read(&destination)?;
        if pending.is_some() {
            before.confirm_deletions(&cp.dir.join("work"), &after)?;
        }
        let patch = git::patch(&cp.dir)?;
        let digest = format!("{:x}", Sha256::digest(&patch));
        if pending.is_none()
            && (cp.record.proposed_files.as_deref() != Some(&after.hash())
                || cp.record.patch_sha256.as_deref() != Some(&digest))
        {
            return Err(CORRUPT);
        }
        if patch.is_empty() != before.summary(&after).is_empty() {
            return Err(CORRUPT);
        }
        Ok(Self {
            before,
            after,
            digest,
            candidate,
            patch,
            pending,
        })
    }

    fn acceptance(&self, cp: &Checkpoint) -> Acceptance {
        let Some(receipt) = &cp.record.acceptance else {
            return Acceptance::NotRun;
        };
        match receipt.candidate_sha256.as_deref() {
            Some(verified) if verified != self.candidate => Acceptance::Stale,
            None if receipt.status == Acceptance::Passed => Acceptance::Unknown,
            _ => receipt.status,
        }
    }

    fn summary(&self, cp: &Checkpoint, include_patch: bool) -> Value {
        let mut row = info(cp);
        self.details(&mut row, cp, include_patch);
        row
    }

    fn details(&self, row: &mut Value, cp: &Checkpoint, include_patch: bool) {
        row["acceptance"] = json!(self.acceptance(cp));
        row["candidate_sha256"] = json!(self.candidate);
        row["patch_sha256"] = json!(self.digest);
        row["patch_bytes"] = json!(self.patch.len());
        row["files"] = json!(self.before.summary(&self.after));
        if include_patch {
            match std::str::from_utf8(&self.patch) {
                Ok(text) => row["patch"] = json!(text),
                Err(_) => row["patch_base64"] = json!(STANDARD.encode(&self.patch)),
            }
        }
    }

    fn sides(&self, reverse: bool) -> (&Tree, &Tree) {
        if reverse {
            (&self.after, &self.before)
        } else {
            (&self.before, &self.after)
        }
    }

    fn guard(&self, root: &Path, applied: bool, pinned: bool) -> Result<String> {
        if applied && pinned {
            self.after.pinned(root)
        } else {
            fingerprint(root)
        }
    }

    fn seal(&mut self, cp: &mut Checkpoint, status: Status) -> Result<()> {
        cp.record.status = status;
        cp.record.candidate_sha256 = Some(self.candidate.clone());
        cp.record.patch_sha256 = Some(self.digest.clone());
        cp.record.proposed_files = Some(self.after.hash());
        if let Some(temp) = &mut self.pending {
            temp.keep = true;
        }
        cp.save()
    }
}

fn decide(store: &Store, cp: &mut Checkpoint, action: Action, digest: &str) -> Result<Value> {
    let status = match (cp.record.status, action) {
        (Status::Pending, Action::Discard) => Status::Discarded,
        (Status::Pending, Action::Apply) => Status::Applying,
        (Status::Applied, Action::Undo) => Status::Undoing,
        (Status::Applying | Status::Undoing, _) => return Err(RECONCILE),
        _ => return Err("checkpoint_action_not_available"),
    };
    let mut proposal = Proposal::open(cp)?;
    if digest != proposal.digest {
        return Err("patch_confirmation_mismatch");
    }
    if action == Action::Discard {
        proposal.seal(cp, status)?;
    } else {
        write_patch(store, cp, &mut proposal, status)?;
    }
    Ok(proposal.summary(cp, false))
}

fn write_patch(
    store: &Store,
    cp: &mut Checkpoint,
    proposal: &mut Proposal,
    status: Status,
) -> Result<()> {
    let reverse = status == Status::Undoing;
    let expected = if reverse {
        cp.record.applied_sha256.clone().ok_or(CORRUPT)?
    } else {
        cp.record.baseline.clone()
    };
    let (source, target) = proposal.sides(reverse);
    store.verify()?;
    let side = if reverse {
        Side::Proposed
    } else {
        Side::Original
    };
    source.verify(&store.root, target, side, false)?;
    target.check_layout(&store.root)?;
    let parents = Parents::collect(&store.root, source, target, &mut cp.record, reverse)?;
    if proposal.guard(&store.root, reverse, cp.record.pinned_before.is_some())? != expected {
        return Err(DRIFT);
    }
    // Any ordinary file can be a Git excludes file. Never let a changed
    // visibility rule redefine which existing files are checked on undo.
    if !reverse {
        cp.record.pinned_before = Some(source.pinned(&store.root)?);
    }
    // Once the applying/undoing marker may be durable, even an identity
    // recheck failure requires inspection before taking another action.
    proposal.seal(cp, status).map_err(|_| RECONCILE)?;
    apply(store, cp, proposal, reverse, &expected, parents).map_err(|_| RECONCILE)
}

fn apply(
    store: &Store,
    cp: &mut Checkpoint,
    proposal: &Proposal,
    reverse: bool,
    expected: &str,
    parents: Parents,
) -> Result<()> {
    // From this point on a crash may indicate an uncertain effect. Never
    // automatically resend a patch from an applying/undoing checkpoint.
    store.verify()?;
    if proposal.guard(&store.root, reverse, cp.record.pinned_before.is_some())? != expected {
        return Err(RECONCILE);
    }
    git::apply(&store.root, &proposal.patch, reverse)?;
    store.verify()?;
    parents.restore()?;
    let (source, target) = proposal.sides(reverse);
    target.verify(
        &store.root,
        source,
        if reverse {
            Side::Original
        } else {
            Side::Proposed
        },
        true,
    )?;
    finish(cp, &store.root, target, reverse)
}

fn finish(cp: &mut Checkpoint, root: &Path, target: &Tree, reverse: bool) -> Result<()> {
    let current = if cp.record.pinned_before.is_some() {
        target.pinned(root)
    } else {
        fingerprint(root)
    }?;
    if reverse {
        if current
            != *cp
                .record
                .pinned_before
                .as_ref()
                .unwrap_or(&cp.record.baseline)
        {
            return Err(RECONCILE);
        }
        cp.record.status = Status::Undone;
    } else {
        cp.record.applied_sha256 = Some(current);
        cp.record.status = Status::Applied;
    }
    cp.save()
}
