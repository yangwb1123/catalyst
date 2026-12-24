//! Git prunes empty parents after a deletion. Preserve the pre-existing
//! directories and their current permissions, including across an undo.
use std::{
    collections::BTreeSet,
    fs,
    io::ErrorKind,
    os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt, PermissionsExt},
    path::{Path, PathBuf},
};

use super::{
    files::Tree,
    store::{Record, Result},
};

const CONFLICT: &str = "project_directory_conflict";

pub(super) struct Parents(Vec<(PathBuf, u32)>);

fn metadata(path: &Path) -> Result<Option<u32>> {
    match path.symlink_metadata() {
        Ok(m) if m.is_dir() && m.mode() & 0o7000 == 0 => Ok(Some(m.mode() & 0o777)),
        Err(e) if e.kind() == ErrorKind::NotFound => Ok(None),
        _ => Err(CONFLICT),
    }
}

impl Parents {
    pub(super) fn collect(
        root: &Path,
        source: &Tree,
        target: &Tree,
        record: &mut Record,
        reverse: bool,
    ) -> Result<Self> {
        // The two sealed trees determine the same ordered parent paths in
        // both directions. Only store a presence bit per path in the record.
        let names: BTreeSet<_> = source
            .changed(target)
            .into_iter()
            .flat_map(|file| file.ancestors().skip(1))
            .filter(|path| !path.as_os_str().is_empty())
            .collect();
        let saved = if reverse {
            let bits = record.existing_parents.as_deref().ok_or(CONFLICT)?;
            if bits.len() != names.len() || !bits.bytes().all(|b| matches!(b, b'0' | b'1')) {
                return Err(CONFLICT);
            }
            Some(bits.as_bytes())
        } else {
            None
        };
        let mut keep = Vec::new();
        let mut presence = String::with_capacity(names.len());
        for (i, relative) in names.into_iter().enumerate() {
            let path = root.join(relative);
            let mode = metadata(&path)?;
            presence.push(if mode.is_some() { '1' } else { '0' });
            if saved.map_or(mode.is_some(), |bits| bits[i] == b'1') {
                keep.push((path, mode.ok_or(CONFLICT)?));
            }
        }
        if !reverse {
            record.existing_parents = Some(presence);
        }
        Ok(Self(keep))
    }

    pub(super) fn restore(self) -> Result<()> {
        for (path, mode) in self.0 {
            match metadata(&path)? {
                Some(current) if current == mode => continue,
                // A delete followed by an addition in the same directory
                // can cause Git to prune and recreate it under umask 077.
                Some(0o700) => {}
                Some(_) => return Err(CONFLICT),
                None => fs::DirBuilder::new()
                    .mode(0o700)
                    .create(&path)
                    .map_err(|_| CONFLICT)?,
            }
            let dir = fs::File::options()
                .read(true)
                .custom_flags(libc::O_NOFOLLOW | libc::O_DIRECTORY)
                .open(&path)
                .map_err(|_| CONFLICT)?;
            let info = dir.metadata().map_err(|_| CONFLICT)?;
            if info.uid() != nix::unistd::geteuid().as_raw() || info.mode() & 0o7777 != 0o700 {
                return Err(CONFLICT);
            }
            dir.set_permissions(fs::Permissions::from_mode(mode))
                .map_err(|_| CONFLICT)?;
        }
        Ok(())
    }
}
