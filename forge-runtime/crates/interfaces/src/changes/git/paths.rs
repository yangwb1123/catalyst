//! Reject non-file operations and path conflicts before Git opens any
//! destination. Git also checks paths when it actually applies the patch.
use nix::{
    errno::Errno,
    fcntl::{AtFlags, OFlag, open, openat},
    sys::stat::{Mode, SFlag, fstatat},
};
use std::{collections::HashSet, os::fd::OwnedFd, path::Path};

const INVALID: &str = "changes_unsafe_patch";
const CONFLICT: &str = "changes_path_conflict";

pub(super) fn validate(root: &Path, diff: &[u8], paths: &[u8]) -> Result<(), &'static str> {
    let count = check_headers(diff)?;
    let dir = open(root, flags(), Mode::empty()).map_err(|_| CONFLICT)?;
    let marker = kind(&dir, b".git").map_err(|_| CONFLICT)?;
    if !matches!(marker, SFlag::S_IFREG | SFlag::S_IFDIR) {
        return Err(CONFLICT);
    }
    let mut seen = HashSet::new();
    for record in paths.split_inclusive(|b| *b == 0) {
        // --numstat -z separates two counts from an unquoted raw pathname.
        // Further tabs and newlines belong to the pathname.
        let fields = record.strip_suffix(&[0]).ok_or(INVALID)?;
        let path = fields.splitn(3, |b| *b == b'\t').nth(2).ok_or(INVALID)?;
        if !seen.insert(path) {
            return Err(INVALID);
        }
        check_path(&dir, path)?;
    }
    (seen.len() == count).then_some(()).ok_or(INVALID)
}

fn check_headers(patch: &[u8]) -> Result<usize, &'static str> {
    let mut count = 0;
    for line in patch.split(|b| *b == b'\n') {
        if line.starts_with(b"diff --git ") {
            count += 1;
        } else if line.starts_with(b"rename ") || line.starts_with(b"copy ") {
            return Err(INVALID);
        } else if [b"new ".as_slice(), b"old ", b"deleted "]
            .iter()
            .any(|prefix| line.starts_with(prefix))
        {
            if !matches!(
                line,
                b"new file mode 100644"
                    | b"new file mode 100755"
                    | b"deleted file mode 100644"
                    | b"deleted file mode 100755"
                    | b"old mode 100644"
                    | b"old mode 100755"
                    | b"new mode 100644"
                    | b"new mode 100755"
            ) {
                return Err(INVALID);
            }
        } else if let Some(index) = line.strip_prefix(b"index ")
            && let Some(mode) = index.splitn(2, |b| *b == b' ').nth(1)
            && !matches!(mode, b"100644" | b"100755")
        {
            return Err(INVALID);
        }
    }
    Ok(count)
}

fn flags() -> OFlag {
    OFlag::O_RDONLY | OFlag::O_DIRECTORY | OFlag::O_NOFOLLOW | OFlag::O_CLOEXEC
}

fn kind(dir: &OwnedFd, name: &[u8]) -> Result<SFlag, Errno> {
    let stat = fstatat(dir, name, AtFlags::AT_SYMLINK_NOFOLLOW)?;
    Ok(SFlag::from_bits_truncate(stat.st_mode) & SFlag::S_IFMT)
}

fn check_path(root: &OwnedFd, path: &[u8]) -> Result<(), &'static str> {
    let mut parts = path.split(|b| *b == b'/');
    if parts
        .clone()
        .any(|part| matches!(part, b"" | b"." | b"..") || part.eq_ignore_ascii_case(b".git"))
    {
        return Err(INVALID);
    }
    let leaf = parts.next_back().ok_or(INVALID)?;
    let mut parent = None;
    for part in parts {
        match openat(
            parent.as_ref().unwrap_or(root),
            part,
            flags(),
            Mode::empty(),
        ) {
            Ok(fd) => parent = Some(fd),
            Err(Errno::ENOENT) => return Ok(()),
            Err(_) => return Err(CONFLICT),
        }
    }
    match kind(parent.as_ref().unwrap_or(root), leaf) {
        Ok(SFlag::S_IFREG) | Err(Errno::ENOENT) => Ok(()),
        _ => Err(CONFLICT),
    }
}
