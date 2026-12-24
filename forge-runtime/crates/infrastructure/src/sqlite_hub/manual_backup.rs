//! Explicit, pre-upgrade Hub backup. Never use the migration-capable store opener here.

use std::{
    fs,
    io::{self, Read},
    path::{Path, PathBuf},
};

use rusqlite::{
    Connection, OpenFlags,
    backup::{Backup, StepResult},
};
use serde::Serialize;
use sha2::{Digest, Sha256};
use tempfile::{Builder, NamedTempFile, TempDir};

use super::{
    HubStoreError, SCHEMA_VERSION, database_open, location, reentry, schema_version, sqlite_error,
    unavailable,
};

/// Receipt for a verified single-file snapshot, relative to the Hub state directory.
#[derive(Debug, Serialize)]
pub struct HubBackup {
    pub schema_version: i64,
    pub backup_file: String,
    pub size_bytes: u64,
    pub sha256: String,
}

/// Copies an existing private WAL Hub to a fresh file in its backups directory.
/// Pause writers for the upgrade. A complete WAL/SHM pair is read through live
/// `SQLite` locking. A clean source stays sidecar-free for immutable Run readers.
///
/// # Errors
///
/// Rejects missing, unsafe, changing, unsupported or corrupt sources, failed
/// snapshot checks, and publication errors. Never creates or migrates the Hub.
pub fn backup_hub(database: &Path) -> Result<HubBackup, HubStoreError> {
    let state = database
        .parent()
        .ok_or_else(|| unavailable("missing Hub parent"))?;
    let (source, cold) = open_source(database)?;
    let version = schema_version(&source).map_err(sqlite_error)?;
    let root = backup_directory(state)?;
    let staging_dir = private_stage(&root)?;
    let file = Builder::new()
        .prefix(&format!("hub-v{version}-manual-"))
        .rand_bytes(16)
        .suffix(".sqlite3")
        .tempfile_in(staging_dir.path())
        .map_err(unavailable)?;
    copy_snapshot(&source, file.path())?;
    drop(source);
    if let Some(before) = cold
        && before != location::inspect_existing_read_only(database)?
    {
        return Err(unavailable(
            "Hub changed during backup, pause writers and retry",
        ));
    }
    verify_snapshot(file.path(), version)?;
    publish(file, &root, version)
}

fn open_source(
    path: &Path,
) -> Result<(Connection, Option<location::ExistingDatabaseIdentity>), HubStoreError> {
    let versions = (1..=SCHEMA_VERSION).collect::<Vec<_>>();
    let requirement = "a supported Hub schema for backup";
    // Never retry an invalid live open as immutable, which would ignore WAL data.
    match fs::symlink_metadata(location::auxiliary_path(path, "-wal")) {
        Ok(_) => {
            let source = reentry::open_existing_live_read_only_database(
                path,
                &versions,
                requirement,
                false,
            )?;
            check_wal_layout(&location::auxiliary_path(path, "-wal"))?;
            Ok((source, None))
        }
        Err(error) if error.kind() == io::ErrorKind::NotFound => {
            let before = location::inspect_existing_read_only(path)?;
            let source = database_open::open_existing_validated_read_only_database(
                path,
                &versions,
                requirement,
            )?;
            Ok((source, Some(before)))
        }
        Err(error) => Err(unavailable(error)),
    }
}

// SQLite recovery can ignore a bad WAL header or a partial trailing frame.
// Reject these before copying. SQLite still interprets the frames and commits.
fn check_wal_layout(path: &Path) -> Result<(), HubStoreError> {
    let meta = location::checked_database_metadata(path)?;
    location::verify_private_file_permissions(path, &meta)?;
    if meta.len() == 0 {
        return Ok(());
    }
    let mut header = [0_u8; 32];
    fs::File::open(path)
        .and_then(|mut wal| wal.read_exact(&mut header))
        .map_err(unavailable)?;
    let word =
        |i: usize| u32::from_be_bytes([header[i], header[i + 1], header[i + 2], header[i + 3]]);
    let page = word(8);
    let big_endian = word(0) & 1 != 0;
    let read = |i| {
        if big_endian {
            word(i)
        } else {
            word(i).swap_bytes()
        }
    };
    let (mut a, mut b) = (0_u32, 0_u32);
    for i in [0, 8, 16] {
        a = a.wrapping_add(read(i)).wrapping_add(b);
        b = b.wrapping_add(read(i + 4)).wrapping_add(a);
    }
    if !matches!(word(0), 0x377f_0682 | 0x377f_0683)
        || word(4) != 3_007_000
        || !(512..=65_536).contains(&page)
        || !page.is_power_of_two()
        || (a, b) != (word(24), word(28))
        || !meta
            .len()
            .saturating_sub(32)
            .is_multiple_of(u64::from(page) + 24)
    {
        return Err(HubStoreError::Corrupt {
            message: "invalid SQLite WAL header or partial frame, backup refused".into(),
        });
    }
    Ok(())
}

fn backup_directory(state: &Path) -> Result<PathBuf, HubStoreError> {
    let root = state.join("backups");
    let builder = fs::DirBuilder::new();
    #[cfg(unix)]
    let builder = {
        use std::os::unix::fs::DirBuilderExt;
        let mut builder = builder;
        builder.mode(0o700);
        builder
    };
    match builder.create(&root) {
        Ok(()) => sync_directory(state)?,
        Err(error) if error.kind() == io::ErrorKind::AlreadyExists => {}
        Err(error) => return Err(unavailable(error)),
    }
    location::verify_existing_private_parent(&root.join("snapshot"))?;
    Ok(root)
}

fn private_stage(root: &Path) -> Result<TempDir, HubStoreError> {
    let mut builder = Builder::new();
    builder.prefix(".hub-backup-");
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        builder.permissions(fs::Permissions::from_mode(0o700));
    }
    builder.tempdir_in(root).map_err(unavailable)
}

fn copy_snapshot(source: &Connection, path: &Path) -> Result<(), HubStoreError> {
    let flags = OpenFlags::SQLITE_OPEN_READ_WRITE | OpenFlags::SQLITE_OPEN_NO_MUTEX;
    let mut target = Connection::open_with_flags(path, flags).map_err(sqlite_error)?;
    // A single step pins one source snapshot and never retries a busy writer forever.
    let result = Backup::new(source, &mut target)
        .and_then(|backup| backup.step(-1))
        .map_err(sqlite_error)?;
    if result != StepResult::Done {
        return Err(unavailable(
            "Hub backup incomplete, pause writers and retry",
        ));
    }
    target.close().map_err(|(_, error)| sqlite_error(error))
}

fn verify_snapshot(path: &Path, version: i64) -> Result<(), HubStoreError> {
    let db = database_open::open_existing_validated_read_only_database(
        path,
        &[version],
        "the source Hub schema version",
    )?;
    let integrity: String = db
        .query_row("PRAGMA integrity_check", [], |row| row.get(0))
        .map_err(sqlite_error)?;
    let broken_reference = db
        .prepare("PRAGMA foreign_key_check")
        .and_then(|mut statement| statement.exists([]))
        .map_err(sqlite_error)?;
    if integrity != "ok" || broken_reference {
        return Err(HubStoreError::Corrupt {
            message: "Hub backup failed integrity or foreign key checks".into(),
        });
    }
    Ok(())
}

fn publish(mut file: NamedTempFile, root: &Path, version: i64) -> Result<HubBackup, HubStoreError> {
    let name = file
        .path()
        .file_name()
        .and_then(|name| name.to_str())
        .ok_or_else(|| unavailable("invalid generated backup name"))?;
    let target = root.join(name);
    let backup_file = format!("backups/{name}");
    file.as_file().sync_all().map_err(unavailable)?;
    let mut hash = Sha256::new();
    let size_bytes = io::copy(file.as_file_mut(), &mut hash).map_err(unavailable)?;
    location::verify_existing_private_parent(&target)?;
    location::reject_auxiliary_files(&target)?;
    file.persist_noclobber(&target)
        .map_err(|error| unavailable(error.error))?;
    sync_directory(root)?;
    Ok(HubBackup {
        schema_version: version,
        backup_file,
        size_bytes,
        sha256: format!("{:x}", hash.finalize()),
    })
}

#[cfg(unix)]
fn sync_directory(path: &Path) -> Result<(), HubStoreError> {
    fs::File::open(path)
        .and_then(|file| file.sync_all())
        .map_err(unavailable)
}

#[cfg(not(unix))]
fn sync_directory(_path: &Path) -> Result<(), HubStoreError> {
    Ok(())
}
