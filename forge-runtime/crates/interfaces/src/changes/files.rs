//! Compare ordinary files without attributing pre-existing edits to the Agent.
//! The private copies contain no .git metadata and no ignored build output.
use super::store::Result;
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use std::{
    collections::{BTreeMap, BTreeSet},
    fs::{self, File, Permissions},
    io::{self, ErrorKind, Read},
    os::unix::fs::{MetadataExt, OpenOptionsExt, PermissionsExt},
    path::{Path, PathBuf},
};

const INVALID: &str = "invalid_checkpoint_files";
const LIMIT: &str = "checkpoint_file_limit";
const CONFLICT: &str = "project_file_conflict";
const MAX_BYTES: u64 = 1024 * 1024 * 1024;
const MAX_PATHS: usize = 100_000;

#[derive(PartialEq, Eq)]
struct Entry {
    digest: [u8; 32],
    mode: u32,
}

#[derive(Clone, Copy)]
pub(super) enum Side {
    Original,
    Proposed,
}

pub(super) struct Tree(BTreeMap<PathBuf, Entry>);

fn open(path: &Path) -> Result<File> {
    let file = File::options()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)
        .map_err(|_| INVALID)?;
    let meta = file.metadata().map_err(|_| INVALID)?;
    if !meta.is_file() || meta.nlink() != 1 || meta.mode() & 0o7000 != 0 {
        return Err(INVALID);
    }
    Ok(file)
}

fn observe(file: &File, budget: &mut u64) -> Result<Entry> {
    let meta = file.metadata().map_err(|_| INVALID)?;
    *budget = budget.checked_sub(meta.len()).ok_or(LIMIT)?;
    let mut sha = Sha256::new();
    let len = io::copy(&mut file.take(meta.len() + 1), &mut sha).map_err(|_| INVALID)?;
    let now = file.metadata().map_err(|_| INVALID)?;
    if len != meta.len() || now.ctime() != meta.ctime() || now.ctime_nsec() != meta.ctime_nsec() {
        return Err(INVALID);
    }
    Ok(Entry {
        digest: sha.finalize().into(),
        mode: meta.mode() & 0o777,
    })
}

impl Tree {
    pub(super) fn read(root: &Path) -> Result<Self> {
        let mut files = BTreeMap::new();
        let mut stack = vec![PathBuf::new()];
        let mut budget = MAX_BYTES;
        let mut count = 0;
        while let Some(dir) = stack.pop() {
            let folder = root.join(&dir);
            if !folder.symlink_metadata().is_ok_and(|m| m.is_dir()) {
                return Err(INVALID);
            }
            for item in fs::read_dir(folder).map_err(|_| INVALID)? {
                count += 1;
                if count > MAX_PATHS * 2 {
                    return Err(LIMIT);
                }
                let item = item.map_err(|_| INVALID)?;
                let name = item.file_name();
                if name.eq_ignore_ascii_case(".git") || name.to_str().is_none() {
                    return Err(INVALID);
                }
                let path = dir.join(name);
                let kind = item.file_type().map_err(|_| INVALID)?;
                if kind.is_dir() {
                    stack.push(path);
                } else if kind.is_file() {
                    if files.len() >= MAX_PATHS {
                        return Err(LIMIT);
                    }
                    files.insert(path, observe(&open(&item.path())?, &mut budget)?);
                } else {
                    return Err(INVALID);
                }
            }
        }
        Ok(Self(files))
    }

    pub(super) fn hash(&self) -> String {
        let mut hash = Sha256::new_with_prefix(b"forge-review-files/v1\0");
        for (path, entry) in &self.0 {
            hash.update(path.as_os_str().as_encoded_bytes());
            hash.update([0]);
            hash.update(entry.mode.to_be_bytes());
            hash.update(entry.digest);
        }
        format!("{:x}", hash.finalize())
    }

    pub(super) fn changed<'a>(&'a self, other: &'a Self) -> BTreeSet<&'a PathBuf> {
        self.0
            .keys()
            .chain(other.0.keys())
            .filter(|path| match (self.0.get(*path), other.0.get(*path)) {
                (Some(a), Some(b)) => a.digest != b.digest || (a.mode ^ b.mode) & 0o100 != 0,
                _ => true,
            })
            .collect()
    }

    pub(super) fn check_layout(&self, root: &Path) -> Result<()> {
        crate::agent_candidate::check_layout(root, self.0.keys().map(PathBuf::as_path))
    }

    pub(super) fn pinned(&self, root: &Path) -> Result<String> {
        crate::agent_candidate::pinned_fingerprint(root, self.0.keys().map(PathBuf::as_path))
    }

    pub(super) fn summary(&self, after: &Self) -> Vec<Value> {
        self.changed(after)
            .into_iter()
            .map(|path| {
                let change = if !self.0.contains_key(path) {
                    "added"
                } else if !after.0.contains_key(path) {
                    "deleted"
                } else {
                    "modified"
                };
                json!({"path":path,"change":change})
            })
            .collect()
    }

    pub fn confirm_deletions(&self, work: &Path, after: &Self) -> Result<()> {
        for relative in self.0.keys().filter(|path| !after.0.contains_key(*path)) {
            verify_parents(work, relative)?;
            if !work
                .join(relative)
                .symlink_metadata()
                .is_err_and(|e| e.kind() == ErrorKind::NotFound)
            {
                return Err("review_file_hidden_by_index");
            }
        }
        Ok(())
    }

    // Check even paths omitted from git ls-files (ignored collisions or
    // paths newly hidden by an edited .gitignore). Never replace a symlink.
    pub(super) fn verify(&self, root: &Path, other: &Self, side: Side, post: bool) -> Result<()> {
        let mut remaining = MAX_BYTES;
        for relative in self.changed(other) {
            let path = root.join(relative);
            verify_parents(root, relative)?;
            let Some(expected) = self.0.get(relative) else {
                if !path
                    .symlink_metadata()
                    .is_err_and(|e| e.kind() == ErrorKind::NotFound)
                {
                    return Err(CONFLICT);
                }
                continue;
            };
            let file = open(&path).map_err(|_| CONFLICT)?;
            let actual = observe(&file, &mut remaining)?;
            if expected.digest != actual.digest || (expected.mode ^ actual.mode) & 0o100 != 0 {
                return Err(CONFLICT);
            }
            let mode = match side {
                Side::Original => expected.mode,
                Side::Proposed => {
                    other
                        .0
                        .get(relative)
                        .map_or(0o600 | (expected.mode & 0o100), |prior| {
                            if (prior.mode ^ expected.mode) & 0o100 == 0 {
                                prior.mode
                            } else if expected.mode & 0o100 == 0 {
                                prior.mode & 0o666
                            } else {
                                prior.mode | 0o100
                            }
                        })
                }
            };
            if mode != actual.mode {
                if !post {
                    return Err(CONFLICT);
                }
                file.set_permissions(Permissions::from_mode(mode))
                    .map_err(|_| CONFLICT)?;
            }
        }
        Ok(())
    }
}

fn verify_parents(root: &Path, path: &Path) -> Result<()> {
    let mut dir = root.to_owned();
    for component in path.parent().ok_or(CONFLICT)?.components() {
        dir.push(component);
        match dir.symlink_metadata() {
            Ok(info) if info.is_dir() => {}
            Err(err) if err.kind() == ErrorKind::NotFound => return Ok(()),
            _ => return Err(CONFLICT),
        }
    }
    Ok(())
}
