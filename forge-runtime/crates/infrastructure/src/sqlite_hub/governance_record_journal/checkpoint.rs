use std::{
    fs,
    io::ErrorKind,
    path::{Path, PathBuf},
    time::SystemTime,
};

use crate::runtime_domain::HubStoreError;

/// Check the immutable opener's quiescent checkpoint assumption around the
/// later query too. This is a local stability guard, not a writer lock or an
/// authenticated filesystem snapshot.
#[derive(Debug, Eq, PartialEq)]
pub(super) struct Stamp {
    canonical_path: PathBuf,
    length: u64,
    modified: SystemTime,
    readonly: bool,
    #[cfg(unix)]
    unix: UnixStamp,
}

impl Stamp {
    pub(super) fn capture(path: &Path) -> Result<Self, HubStoreError> {
        let metadata = fs::symlink_metadata(path).map_err(unavailable)?;
        if !metadata.is_file() {
            return Err(unavailable("checkpoint must be a regular non-symlink file"));
        }
        check_sidecars(path)?;
        let canonical_path = fs::canonicalize(path).map_err(unavailable)?;
        if canonical_path != path {
            check_sidecars(&canonical_path)?;
        }
        Ok(Self {
            canonical_path,
            length: metadata.len(),
            modified: metadata.modified().map_err(unavailable)?,
            readonly: metadata.permissions().readonly(),
            #[cfg(unix)]
            unix: UnixStamp::from(&metadata),
        })
    }
}

fn check_sidecars(path: &Path) -> Result<(), HubStoreError> {
    for suffix in ["-wal", "-shm", "-journal"] {
        let mut name = path.as_os_str().to_os_string();
        name.push(suffix);
        match fs::symlink_metadata(name) {
            Ok(_) => return Err(unavailable("checkpoint must not have SQLite sidecars")),
            Err(error) if error.kind() == ErrorKind::NotFound => {}
            Err(error) => return Err(unavailable(error)),
        }
    }
    Ok(())
}

pub(super) fn unavailable(reason: impl std::fmt::Display) -> HubStoreError {
    HubStoreError::Unavailable {
        message: format!("governance claim provenance: {reason}"),
    }
}

#[cfg(unix)]
#[derive(Debug, Eq, PartialEq)]
struct UnixStamp {
    device: u64,
    inode: u64,
    links: u64,
    mode: u32,
    changed: (i64, i64),
}

#[cfg(unix)]
impl From<&fs::Metadata> for UnixStamp {
    fn from(metadata: &fs::Metadata) -> Self {
        use std::os::unix::fs::MetadataExt;

        Self {
            device: metadata.dev(),
            inode: metadata.ino(),
            links: metadata.nlink(),
            mode: metadata.mode(),
            changed: (metadata.ctime(), metadata.ctime_nsec()),
        }
    }
}
