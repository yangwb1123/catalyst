//! Keep an idle Hub compatible with immutable Run readers. Only reuse a
//! cold connection while both the file identity and absence of sidecars hold.
use std::{
    fs, io,
    path::{Path, PathBuf},
    thread,
    time::Duration,
};

use rusqlite::{Connection, Transaction, TransactionBehavior};

use super::{
    HubStoreError, location, open_existing_current_read_only_database, reentry, sqlite_error,
    unavailable,
};

pub(in crate::sqlite_hub) struct RuntimeConnection {
    database: PathBuf,
    cold: Option<(location::ExistingDatabaseIdentity, Connection)>,
}

impl RuntimeConnection {
    pub(in crate::sqlite_hub) fn new(database: &Path) -> Self {
        Self {
            database: database.to_owned(),
            cold: None,
        }
    }

    pub(in crate::sqlite_hub) fn snapshot<T>(
        &mut self,
        read: impl Fn(&Transaction<'_>) -> Result<T, HubStoreError>,
    ) -> Result<T, HubStoreError> {
        // WAL/SHM can appear, grow or close during an open. Retry only availability
        // errors and repeat all path, schema and scope checks on every retry.
        let mut result = self.read_once(&read);
        for delay in [20, 60, 120] {
            if !matches!(result, Err(HubStoreError::Unavailable { .. })) {
                break;
            }
            self.cold = None;
            thread::sleep(Duration::from_millis(delay));
            result = self.read_once(&read);
        }
        result
    }

    fn read_once<T>(
        &mut self,
        read: impl FnOnce(&Transaction<'_>) -> Result<T, HubStoreError>,
    ) -> Result<T, HubStoreError> {
        match fs::symlink_metadata(location::auxiliary_path(&self.database, "-wal")) {
            Ok(_) => {
                self.cold = None;
                return live_page(&self.database, read);
            }
            Err(error) if error.kind() == io::ErrorKind::NotFound => {}
            Err(error) => return Err(unavailable(error)),
        }
        let before = location::inspect_existing_read_only(&self.database)?;
        let mut connection = match self.cold.take() {
            Some((previous, connection)) if previous == before => connection,
            _ => open_existing_current_read_only_database(&self.database)?,
        };
        let result = page(&mut connection, read);
        if before != location::inspect_existing_read_only(&self.database)? {
            return Err(unavailable("Hub changed during local history read"));
        }
        self.cold = Some((before, connection));
        result
    }
}

// Never cache live handles across pages. A writer can replace its WAL and SHM
// between polls, and an old handle could report superseded ownership metadata.
fn live_page<T>(
    database: &Path,
    read: impl FnOnce(&Transaction<'_>) -> Result<T, HubStoreError>,
) -> Result<T, HubStoreError> {
    let before = live_files(database)?;
    let mut connection = match reentry::observer_connection(database) {
        Err(error @ HubStoreError::Corrupt { .. }) => {
            // The validated opener may encounter a partially initialized SHM
            // or a WAL being reset. Retry only if a file demonstrably changed.
            for delay in [5, 15, 40] {
                thread::sleep(Duration::from_millis(delay));
                let after = live_files(database)?;
                if before.iter().zip(&after).any(|(a, b)| changed(a, b)) {
                    return Err(unavailable("Hub files changed during local history open"));
                }
            }
            return Err(error);
        }
        result => result?,
    };
    let result = page(&mut connection, |tx| {
        reentry::validate_observer_snapshot(tx)?;
        read(tx)
    });
    // Compare identities using metadata only. Closing another descriptor to
    // a locked file can release a process's POSIX locks.
    let after = live_files(database)?;
    if !before
        .iter()
        .zip(&after)
        .all(|(a, b)| location::same_database_file(a, b))
    {
        return Err(unavailable("Hub files changed during local history read"));
    }
    result
}

fn changed(a: &fs::Metadata, b: &fs::Metadata) -> bool {
    !location::same_database_file(a, b)
        || a.len() != b.len()
        || a.modified().ok() != b.modified().ok()
}

fn live_files(database: &Path) -> Result<[fs::Metadata; 3], HubStoreError> {
    location::verify_existing_private_parent(database)?;
    let metadata = |path: &Path| {
        let file = location::checked_database_metadata(path)?;
        location::verify_private_file_permissions(path, &file)?;
        Ok::<_, HubStoreError>(file)
    };
    Ok([
        metadata(database)?,
        metadata(&location::auxiliary_path(database, "-wal"))?,
        metadata(&location::auxiliary_path(database, "-shm"))?,
    ])
}

fn page<T>(
    connection: &mut Connection,
    read: impl FnOnce(&Transaction<'_>) -> Result<T, HubStoreError>,
) -> Result<T, HubStoreError> {
    let tx = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(sqlite_error)?;
    let result = read(&tx);
    tx.commit().map_err(sqlite_error)?;
    result
}

// A concurrent session creation can advance the WAL during an exact open.
// Retry only the validation/open step. Never retry an event or transaction.
pub(in crate::sqlite_hub) fn open_local_worker_database(
    path: &Path,
) -> Result<Connection, HubStoreError> {
    let mut result = super::open_existing_current_writable_database(path);
    for delay in [20, 60, 120] {
        if !matches!(result, Err(HubStoreError::Unavailable { .. })) {
            break;
        }
        thread::sleep(Duration::from_millis(delay));
        result = super::open_existing_current_writable_database(path);
    }
    result
}
