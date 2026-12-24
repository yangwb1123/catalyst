//! Closing any independent descriptor for the main database releases this
//! process's POSIX locks on it. A background worker keeps `SQLite` open during
//! model calls, so header validation must borrow one retained descriptor.
//! File contents are never cached. Every check reads the current bytes.
use std::{fs::File, io, path::Path};

#[cfg(not(unix))]
pub(super) fn read(path: &Path, bytes: &mut [u8]) -> io::Result<()> {
    use io::Read;
    File::open(path)?.read_exact(bytes)
}

#[cfg(unix)]
pub(in crate::sqlite_hub) use unix::HeaderLease;
#[cfg(unix)]
pub(super) use unix::read;

#[cfg(unix)]
mod unix {
    use super::{File, Path, io};
    use crate::sqlite_hub::schema::{HubStoreError, location, unavailable};
    use std::{
        collections::BTreeMap,
        fs,
        io::Read,
        os::unix::fs::{FileExt, MetadataExt},
        sync::{PoisonError, RwLock},
    };

    type Identity = (u64, u64);
    static HEADERS: RwLock<BTreeMap<Identity, File>> = RwLock::new(BTreeMap::new());

    pub(in crate::sqlite_hub) struct HeaderLease(Identity);

    impl HeaderLease {
        // The caller already owns the exclusive Hub execution guard.
        pub(in crate::sqlite_hub) fn retain(path: &Path) -> Result<Self, HubStoreError> {
            use rustix::fs::{Mode, OFlags, open};
            location::verify_existing_private_parent(path)?;
            let before = location::checked_database_metadata(path)?;
            location::verify_private_file_permissions(path, &before)?;
            let key = (before.dev(), before.ino());
            let mut files = HEADERS.write().unwrap_or_else(PoisonError::into_inner);
            if files.contains_key(&key) {
                return Err(unavailable("local worker already owns database header"));
            }
            let flags = OFlags::RDONLY | OFlags::NOFOLLOW | OFlags::CLOEXEC | OFlags::NONBLOCK;
            let file = File::from(open(path, flags, Mode::empty()).map_err(unavailable)?);
            let meta = file.metadata().map_err(unavailable)?;
            if !location::same_database_file(&before, &meta) {
                return Err(unavailable("local worker database changed"));
            }
            files.insert(key, file);
            Ok(Self(key))
        }
    }

    impl Drop for HeaderLease {
        fn drop(&mut self) {
            HEADERS
                .write()
                .unwrap_or_else(PoisonError::into_inner)
                .remove(&self.0);
        }
    }

    pub(in crate::sqlite_hub::schema) fn read(path: &Path, bytes: &mut [u8]) -> io::Result<()> {
        let files = HEADERS.read().unwrap_or_else(PoisonError::into_inner);
        if !files.is_empty() {
            let meta = fs::symlink_metadata(path)?;
            if let Some(file) = files.get(&(meta.dev(), meta.ino())) {
                return file.read_exact_at(bytes, 0);
            }
        }
        File::open(path)?.read_exact(bytes)
    }
}
