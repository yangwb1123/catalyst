//! Private metadata and locks for a single user's local review copies.
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::{
    fs::{self, File, OpenOptions},
    io::{ErrorKind, Read, Write},
    os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt, PermissionsExt},
    path::{Path, PathBuf},
};

use super::{CapStdAgentWorkspace, is_hex, valid_id};
use crate::{
    args::Args,
    runtime_domain::{MAX_HUB_ENTITY_ID_BYTES, WorkspaceIdentity},
    state_path,
};

pub(super) type Result<T> = std::result::Result<T, &'static str>;
const STATE: &str = "checkpoint_state_unavailable";
const INVALID: &str = "invalid_checkpoint";
const MAX_META: u64 = 256 * 1024;

#[derive(Debug, Clone, Copy, Deserialize, Serialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub(super) enum Status {
    Pending,
    AwaitingApproval,
    Rejected,
    Applying,
    Applied,
    Undoing,
    Undone,
    Discarded,
}

#[derive(Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct ReviewRequest {
    pub requested_at_ms: u64,
    pub decided_at_ms: Option<u64>,
}

#[derive(Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct Record {
    pub id: String,
    pub project: String,
    pub identity: WorkspaceIdentity,
    pub work_identity: WorkspaceIdentity,
    pub baseline: String,
    pub original_files: String,
    pub run_id: Option<String>,
    pub acceptance: Option<crate::agent_acceptance::Receipt>,
    pub candidate_sha256: Option<String>,
    pub pinned_before: Option<String>,
    pub existing_parents: Option<String>,
    pub status: Status,
    pub patch_sha256: Option<String>,
    pub proposed_files: Option<String>,
    pub applied_sha256: Option<String>,
    pub created_at_ms: u64,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub review_request: Option<ReviewRequest>,
}

impl Record {
    fn validate_request(&self) -> Result<()> {
        // A receipt includes the optional Run ID. Bound it before committing
        // a decision so even escaped JSON fits the local transport budget.
        if self.run_id.as_deref().is_some_and(|id| {
            id.is_empty()
                || id.len() > MAX_HUB_ENTITY_ID_BYTES
                || id.chars().any(|ch| ch.is_control() || ch.is_whitespace())
        }) {
            return Err(INVALID);
        }
        let Some(request) = &self.review_request else {
            return match self.status {
                Status::AwaitingApproval | Status::Rejected => Err(INVALID),
                Status::Pending
                    if self.patch_sha256.is_some()
                        || self.proposed_files.is_some()
                        || self.candidate_sha256.is_some()
                        || self.applied_sha256.is_some() =>
                {
                    Err(INVALID)
                }
                _ => Ok(()),
            };
        };
        let decided = match self.status {
            Status::Pending | Status::Discarded => return Err(INVALID),
            Status::AwaitingApproval => false,
            _ => true,
        };
        let hashes = [
            &self.patch_sha256,
            &self.proposed_files,
            &self.candidate_sha256,
        ];
        if request.decided_at_ms.is_some() != decided
            || !self.valid_write_phase()
            || hashes
                .iter()
                .any(|d| !d.as_deref().is_some_and(|s| is_hex(s, 64)))
        {
            return Err(INVALID);
        }
        Ok(())
    }

    // Distinguish consent from evidence that the write reached its final
    // checkpoint. Never acknowledge an incomplete marker as a replay.
    fn valid_write_phase(&self) -> bool {
        if matches!(self.status, Status::AwaitingApproval | Status::Rejected) {
            return self.pinned_before.is_none()
                && self.existing_parents.is_none()
                && self.applied_sha256.is_none();
        }
        let applied = match self.status {
            Status::Applying => self.applied_sha256.is_none(),
            Status::Applied | Status::Undoing | Status::Undone => self
                .applied_sha256
                .as_deref()
                .is_some_and(|d| is_hex(d, 64)),
            _ => false,
        };
        applied
            && self.pinned_before.as_deref().is_some_and(|d| is_hex(d, 64))
            && self
                .existing_parents
                .as_deref()
                .is_some_and(|bits| bits.bytes().all(|b| matches!(b, b'0' | b'1')))
    }
}

pub(super) struct Store {
    pub root: PathBuf,
    pub identity: WorkspaceIdentity,
    pub key: String,
    pub folder: PathBuf,
}

pub(super) struct Checkpoint {
    pub dir: PathBuf,
    pub record: Record,
    guard: File,
}

pub(crate) fn private(path: &Path) -> Result<()> {
    let info = path.symlink_metadata().map_err(|_| STATE)?;
    if !info.is_dir() || info.uid() != nix::unistd::geteuid().as_raw() || info.mode() & 0o077 != 0 {
        return Err("insecure_checkpoint_directory");
    }
    Ok(())
}

pub(crate) fn mkdir(path: &Path) -> Result<()> {
    fs::DirBuilder::new()
        .mode(0o700)
        .create(path)
        .map_err(|_| STATE)?;
    private(path)
}

pub(crate) fn ensure(path: &Path) -> Result<()> {
    match fs::DirBuilder::new().mode(0o700).create(path) {
        Err(e) if e.kind() != ErrorKind::AlreadyExists => return Err(STATE),
        _ => {}
    }
    private(path)
}

// Match the Hub's empty-directory rule before the first checkpoint would
// make a fresh --state-dir nonempty. Never chmod populated user directories.
fn prepare_state(path: &Path) -> Result<()> {
    let folder = File::options()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_DIRECTORY)
        .open(path)
        .map_err(|_| STATE)?;
    let info = folder.metadata().map_err(|_| STATE)?;
    if info.uid() != nix::unistd::geteuid().as_raw() {
        return Err("insecure_checkpoint_directory");
    }
    if info.mode() & 0o077 != 0 && fs::read_dir(path).map_err(|_| STATE)?.next().is_none() {
        folder
            .set_permissions(fs::Permissions::from_mode(0o700))
            .map_err(|_| STATE)?;
    }
    private(path)
}

pub(crate) fn checkpoint_state(args: &Args, root: &Path) -> Result<PathBuf> {
    let db = state_path::hub_database_path(args.state_dir.as_deref()).map_err(|_| STATE)?;
    let state = std::path::absolute(db.parent().ok_or(STATE)?).map_err(|_| STATE)?;
    // Check the nearest existing ancestor before making missing components.
    let existing = state.ancestors().find(|p| p.exists()).ok_or(STATE)?;
    if existing
        .canonicalize()
        .map_err(|_| STATE)?
        .starts_with(root)
        || state
            .components()
            .any(|c| matches!(c, std::path::Component::ParentDir))
    {
        return Err("select_state_outside_project");
    }
    Ok(state)
}

fn checkpoint_home(state: &Path, root: &Path) -> Result<PathBuf> {
    let state = state.canonicalize().map_err(|_| STATE)?;
    let home = state.join("checkpoints-v1");
    if state.starts_with(root) || root.starts_with(&home) {
        return Err("select_state_outside_project");
    }
    Ok(home)
}

pub(super) fn lock(path: &Path) -> Result<File> {
    let file = File::options()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_DIRECTORY)
        .open(path)
        .map_err(|_| STATE)?;
    file.try_lock().map_err(|_| "checkpoint_busy")?;
    Ok(file)
}

impl Store {
    fn at(state: &Path, original: &CapStdAgentWorkspace) -> Result<Self> {
        let root = original.canonical_path().to_owned();
        let identity = original.workspace_identity().clone();
        let key = format!("{:x}", Sha256::digest(root.as_os_str().as_encoded_bytes()));
        let folder = checkpoint_home(state, &root)?.join(&key);
        Ok(Self {
            root,
            identity,
            key,
            folder,
        })
    }

    pub fn open(args: &Args, original: &CapStdAgentWorkspace) -> Result<Self> {
        let state = checkpoint_state(args, original.canonical_path())?;
        fs::DirBuilder::new()
            .mode(0o700)
            .recursive(true)
            .create(&state)
            .map_err(|_| STATE)?;
        prepare_state(&state)?;
        let store = Self::at(&state, original)?;
        ensure(store.folder.parent().ok_or(STATE)?)?;
        ensure(&store.folder)?;
        Ok(store)
    }

    // A query or stale decision must never initialize or chmod private state.
    pub fn existing(args: &Args, original: &CapStdAgentWorkspace) -> Result<Option<Self>> {
        let state = checkpoint_state(args, original.canonical_path())?;
        if !state
            .join("checkpoints-v1")
            .try_exists()
            .map_err(|_| STATE)?
        {
            return Ok(None);
        }
        private(&state)?;
        let store = Self::at(&state, original)?;
        private(store.folder.parent().ok_or(STATE)?)?;
        if !store.folder.try_exists().map_err(|_| STATE)? {
            return Ok(None);
        }
        private(&store.folder)?;
        store.verify()?;
        Ok(Some(store))
    }

    pub fn verify(&self) -> Result<()> {
        let current =
            CapStdAgentWorkspace::open_selected(&self.root).map_err(|_| "project_replaced")?;
        if current.canonical_path() != self.root || current.workspace_identity() != &self.identity {
            return Err("project_replaced");
        }
        Ok(())
    }

    pub fn load(&self, id: &str) -> Result<Checkpoint> {
        if !valid_id(id) {
            return Err(INVALID);
        }
        let dir = self.folder.join(id);
        private(&dir)?;
        let guard = lock(&dir)?;
        let record = read_record(&dir)?;
        if record.project != self.key || record.id != id || record.identity != self.identity {
            return Err("checkpoint_project_mismatch");
        }
        Ok(Checkpoint { dir, record, guard })
    }

    pub fn ids(&self) -> Result<(Vec<String>, bool)> {
        let mut ids = Vec::new();
        for entry in fs::read_dir(&self.folder).map_err(|_| STATE)? {
            let name = entry.map_err(|_| STATE)?.file_name();
            if let Some(id) = name.to_str().filter(|id| valid_id(id)) {
                if ids.len() >= 1024 {
                    return Ok((ids, true));
                }
                ids.push(id.to_owned());
            }
        }
        Ok((ids, false))
    }
}

impl Checkpoint {
    pub fn create(dir: PathBuf, record: Record) -> Result<Self> {
        let guard = lock(&dir)?;
        let saved = Self { dir, record, guard };
        saved.save()?;
        Ok(saved)
    }

    pub fn save(&self) -> Result<()> {
        self.record.validate_request()?;
        let bytes = serde_json::to_vec(&self.record).map_err(|_| INVALID)?;
        if bytes.len() as u64 > MAX_META {
            return Err(INVALID);
        }
        let stage = self
            .dir
            .join(format!(".{:032x}.tmp", rand::random::<u128>()));
        let mut file = OpenOptions::new()
            .write(true)
            .create_new(true)
            .mode(0o600)
            .open(&stage)
            .map_err(|_| STATE)?;
        file.write_all(&bytes)
            .and_then(|()| file.sync_all())
            .map_err(|_| STATE)?;
        fs::rename(stage, self.dir.join("record.json")).map_err(|_| STATE)?;
        self.guard.sync_all().map_err(|_| STATE)
    }
}

fn read_record(dir: &Path) -> Result<Record> {
    let file = File::options()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(dir.join("record.json"))
        .map_err(|_| INVALID)?;
    let info = file.metadata().map_err(|_| INVALID)?;
    if !info.is_file()
        || info.nlink() != 1
        || info.mode() & 0o077 != 0
        || info.uid() != nix::unistd::geteuid().as_raw()
    {
        return Err(INVALID);
    }
    let mut bytes = Vec::new();
    file.take(MAX_META + 1)
        .read_to_end(&mut bytes)
        .map_err(|_| INVALID)?;
    if bytes.len() as u64 > MAX_META {
        return Err(INVALID);
    }
    let record: Record = serde_json::from_slice(&bytes).map_err(|_| INVALID)?;
    record.validate_request()?;
    Ok(record)
}
