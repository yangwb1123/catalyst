use super::{
    Args, CapStdAgentWorkspace, Digest, INVALID, MISSING, Record, Result, Root, Sha256, Status,
    Value, unix_time_millis,
};
use crate::changes::{
    CommandReview,
    store::{checkpoint_state, ensure, mkdir, private},
};
use std::{
    collections::BTreeMap,
    fs::{self, File, TryLockError},
    io::{Read, Write},
    os::unix::fs::{MetadataExt, OpenOptionsExt},
    path::{Path, PathBuf},
    time::{Duration, Instant},
};

const STATE: &str = "command_state_unavailable";
const LIMIT: usize = 128;
const MAX_BYTES: u64 = 40 * 1024;

pub(super) struct Inbox {
    pub project: Root,
    state: PathBuf,
    home: PathBuf,
    folder: PathBuf,
}
impl Inbox {
    pub fn new(args: &Args, original: &CapStdAgentWorkspace) -> Result<Self> {
        let project = Root::of(original);
        let state = checkpoint_state(args, &project.path)?;
        let home = state.join("command-approvals-v1");
        let key = serde_json::to_vec(&project).map_err(|_| INVALID)?;
        let folder = home.join(format!("{:x}", Sha256::digest(key)));
        if project.path.starts_with(&home) {
            return Err("select_state_outside_project");
        }
        Ok(Self {
            project,
            state,
            home,
            folder,
        })
    }

    fn check(&self, create: bool) -> Result<()> {
        self.project.verify()?;
        if !create && !self.home.try_exists().map_err(|_| STATE)? {
            return Err(MISSING);
        }
        private(&self.state)?;
        let state = self.state.canonicalize().map_err(|_| STATE)?;
        if state.starts_with(&self.project.path)
            || self
                .project
                .path
                .starts_with(state.join("command-approvals-v1"))
        {
            return Err("select_state_outside_project");
        }
        for path in [&self.home, &self.folder] {
            if create {
                ensure(path)?;
            } else if path.try_exists().map_err(|_| STATE)? {
                private(path)?;
            } else {
                return Err(MISSING);
            }
        }
        Ok(())
    }

    fn writer(&self) -> Result<File> {
        self.check(false)?;
        File::open(&self.folder).map_err(|_| STATE)
    }

    pub fn transaction(&self) -> Result<File> {
        lock_writer(self.writer()?)
    }

    pub async fn worker_transaction(&self) -> Result<File> {
        let file = self.writer()?;
        tokio::task::spawn_blocking(move || lock_writer(file))
            .await
            .map_err(|_| STATE)?
    }

    pub fn publish(&self, record: &Record) -> Result<File> {
        self.check(true)?;
        let dir = self.folder.join(&record.request.command_id);
        mkdir(&dir)?;
        let live = File::open(dir).map_err(|_| STATE)?;
        live.try_lock().map_err(|_| STATE)?;
        self.save(record)?;
        File::open(&self.folder)
            .and_then(|f| f.sync_all())
            .map_err(|_| STATE)?;
        Ok(live)
    }

    pub fn save(&self, record: &Record) -> Result<()> {
        record.validate(&self.project, &record.request.command_id)?;
        let dir = self.folder.join(&record.request.command_id);
        private(&dir)?;
        let bytes = serde_json::to_vec(record).map_err(|_| INVALID)?;
        if bytes.len() as u64 > MAX_BYTES {
            return Err(INVALID);
        }
        let stage = dir.join(format!(".{:032x}.tmp", rand::random::<u128>()));
        let mut file = File::options()
            .write(true)
            .mode(0o600)
            .create_new(true)
            .open(&stage)
            .map_err(|_| STATE)?;
        file.write_all(&bytes)
            .and_then(|()| file.sync_all())
            .map_err(|_| STATE)?;
        fs::rename(stage, dir.join("record.json")).map_err(|_| STATE)?;
        File::open(dir)
            .and_then(|f| f.sync_all())
            .map_err(|_| STATE)
    }

    pub fn read(&self, id: &str) -> Result<Record> {
        self.check(false)?;
        self.load(id, false)
    }

    fn load(&self, id: &str, only_live: bool) -> Result<Record> {
        if !CommandReview::valid_id(id) {
            return Err(MISSING);
        }
        let dir = self.folder.join(id);
        if !dir.try_exists().map_err(|_| STATE)? {
            return Err(MISSING);
        }
        private(&dir)?;
        // The publisher locks the directory before making record.json visible.
        // Never acquire a probe during that short initialization window.
        let path = dir.join("record.json");
        if !path.try_exists().map_err(|_| STATE)? {
            return Err(MISSING);
        }
        // Shared probes cannot fool each other into observing a dead owner as live.
        let probe = File::open(&dir).map_err(|_| STATE)?;
        let alive = match probe.try_lock_shared() {
            Err(TryLockError::WouldBlock) => true,
            Ok(()) => false,
            Err(_) => return Err(STATE),
        };
        if only_live && !alive {
            return Err(MISSING);
        }
        let mut record = read_latest(&path)?;
        record.validate(&self.project, id)?;
        if matches!(
            record.status,
            Status::Pending | Status::Approved | Status::Executing
        ) {
            if !alive {
                record.status = Status::Interrupted;
            } else if record.status != Status::Executing
                && record.request.expired(unix_time_millis())
            {
                record.status = Status::Expired;
            }
        }
        Ok(record)
    }

    pub fn list(&self, all: bool) -> Result<(Vec<Value>, bool)> {
        match self.check(false) {
            Err(MISSING) => return Ok((vec![], false)),
            result => result?,
        }
        let mut rows = BTreeMap::new();
        let mut truncated = false;
        for entry in fs::read_dir(&self.folder).map_err(|_| STATE)? {
            let id = entry.map_err(|_| STATE)?.file_name();
            let Some(id) = id.to_str().filter(|s| CommandReview::valid_id(s)) else {
                continue;
            };
            let record = match self.load(id, !all) {
                Err(MISSING) => continue,
                result => result?,
            };
            let pending = record.status == Status::Pending;
            if pending || all {
                rows.insert(
                    (pending, record.request.created_at_ms, id.to_owned()),
                    record.metadata(),
                );
                if rows.len() > LIMIT {
                    rows.pop_first();
                    truncated = true;
                }
            }
        }
        Ok((rows.into_values().rev().collect(), truncated))
    }
}

// Allow a competing writer to complete atomic replacement and fsync on a
// busy host. The worker rechecks both deadlines and cancellation under lock.
fn lock_writer(file: File) -> Result<File> {
    let until = Instant::now() + Duration::from_secs(3);
    loop {
        match file.try_lock() {
            Ok(()) => return Ok(file),
            Err(TryLockError::WouldBlock) if Instant::now() < until => {
                std::thread::sleep(Duration::from_millis(10));
            }
            Err(TryLockError::WouldBlock) => return Err("command_busy"),
            Err(_) => return Err(STATE),
        }
    }
}

fn read_latest(path: &Path) -> Result<Record> {
    // A decision or claim can replace the inode after an observer opens it.
    // Retry only that race. Linked aliases and untrusted modes remain errors.
    for _ in 0..4 {
        let file = File::options()
            .read(true)
            .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
            .open(path)
            .map_err(|_| INVALID)?;
        let info = file.metadata().map_err(|_| INVALID)?;
        if info.nlink() != 0 {
            return decode(file, &info);
        }
    }
    Err("command_busy")
}

fn decode(file: File, info: &fs::Metadata) -> Result<Record> {
    if !info.is_file()
        || info.nlink() != 1
        || info.mode() & 0o077 != 0
        || info.uid() != nix::unistd::geteuid().as_raw()
        || info.len() > MAX_BYTES
    {
        return Err(INVALID);
    }
    let mut bytes = Vec::new();
    file.take(MAX_BYTES + 1)
        .read_to_end(&mut bytes)
        .map_err(|_| INVALID)?;
    if bytes.len() as u64 > MAX_BYTES {
        return Err(INVALID);
    }
    serde_json::from_slice(&bytes).map_err(|_| INVALID)
}
