//! Destination operations for an optional copy of a candidate observation.
use std::{
    fs::{self, File, Permissions},
    io::{self, Read, Write},
    os::unix::fs::{MetadataExt, PermissionsExt},
    path::{Component, Path, absolute},
};

use nix::{
    errno::Errno,
    fcntl::{OFlag, open, openat},
    sys::stat::{Mode, mkdirat},
};
use sha2::{Digest, Sha256};

const FAILED: &str = "candidate_snapshot_failed";

fn directory_flags() -> OFlag {
    OFlag::O_RDONLY | OFlag::O_CLOEXEC | OFlag::O_DIRECTORY | OFlag::O_NOFOLLOW
}

fn identity(file: &File) -> Result<(u64, u64), &'static str> {
    let metadata = file.metadata().map_err(|_| FAILED)?;
    Ok((metadata.dev(), metadata.ino()))
}

// Walk even the caller-supplied prefix without following links. Refuse to
// populate a directory inside the original workspace, including ignored paths.
fn directory(root: &File, dest: &Path) -> Result<File, &'static str> {
    let source = identity(root)?;
    let mut dir = File::from(open("/", directory_flags(), Mode::empty()).map_err(|_| FAILED)?);
    for component in absolute(dest).map_err(|_| FAILED)?.components() {
        match component {
            Component::RootDir => {}
            Component::Normal(part) if !part.eq_ignore_ascii_case(".git") => {
                dir = File::from(
                    openat(&dir, part, directory_flags(), Mode::empty()).map_err(|_| FAILED)?,
                );
            }
            _ => return Err(FAILED),
        }
        if identity(&dir)? == source {
            return Err(FAILED);
        }
    }
    Ok(dir)
}

pub(super) fn start(root: &File, dest: &Path) -> Result<File, &'static str> {
    let dir = directory(root, dest)?;
    if fs::read_dir(dest).map_err(|_| FAILED)?.next().is_some() {
        return Err(FAILED);
    }
    verify(root, &dir, dest)?;
    Ok(dir)
}

pub(super) fn verify(root: &File, dir: &File, dest: &Path) -> Result<(), &'static str> {
    if identity(dir)? != identity(&directory(root, dest)?)? {
        return Err(FAILED);
    }
    Ok(())
}

// The observer has already checked every raw path component. Keep using those
// bytes to avoid lossy conversions of non-UTF-8 names.
fn create(dest: &File, path: &[u8]) -> Result<File, &'static str> {
    let mut parts = path.split(|b| *b == b'/');
    let leaf = parts.next_back().ok_or(FAILED)?;
    let mut directory = None;
    for part in parts {
        let parent = directory.as_ref().unwrap_or(dest);
        match mkdirat(parent, part, Mode::S_IRWXU) {
            Ok(()) | Err(Errno::EEXIST) => {}
            Err(_) => return Err(FAILED),
        }
        let fd = openat(parent, part, directory_flags(), Mode::empty()).map_err(|_| FAILED)?;
        directory = Some(File::from(fd));
    }
    let parent = directory.as_ref().unwrap_or(dest);
    let flags =
        OFlag::O_WRONLY | OFlag::O_CLOEXEC | OFlag::O_CREAT | OFlag::O_EXCL | OFlag::O_NOFOLLOW;
    let fd = openat(parent, leaf, flags, Mode::S_IRUSR | Mode::S_IWUSR).map_err(|_| FAILED)?;
    Ok(File::from(fd))
}

pub(super) fn copy(
    dest: &File,
    path: &[u8],
    mode: u32,
    input: &mut impl Read,
    hash: &mut Sha256,
) -> Result<u64, &'static str> {
    let mut file = create(dest, path)?;
    let mut buffer = [0; 8192];
    let mut total = 0;
    loop {
        let size = match input.read(&mut buffer) {
            Ok(0) => break,
            Ok(size) => size,
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(_) => return Err("candidate_read_failed"),
        };
        file.write_all(&buffer[..size]).map_err(|_| FAILED)?;
        hash.update(&buffer[..size]);
        total += size as u64;
    }
    file.set_permissions(Permissions::from_mode(mode & 0o777))
        .map_err(|_| FAILED)?;
    Ok(total)
}
