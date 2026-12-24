//! Endpoint observation for local acceptance. Git selects the names and index
//! entries. The worktree bytes come directly from no-follow file descriptors.
//! Two equal observations cannot rule out a transient change between them.

#[cfg(unix)]
mod materialize;
#[cfg(unix)]
pub(crate) use unix::{check_layout, fingerprint, pinned_fingerprint, snapshot};

#[cfg(not(unix))]
pub(crate) fn fingerprint(_root: &std::path::Path) -> Result<String, &'static str> {
    Err("candidate_unsupported_platform")
}

#[cfg(unix)]
mod unix {
    use std::{
        collections::BTreeSet,
        fs::{self, File},
        io::{self, Read},
        os::unix::{ffi::OsStrExt, fs::MetadataExt},
        path::Path,
        process::{Child, Command, Stdio},
        thread,
        time::{Duration, Instant},
    };

    use nix::{
        errno::Errno,
        fcntl::{AtFlags, FcntlArg, OFlag, fcntl, open, openat, readlinkat},
        sys::stat::{Mode, SFlag, fstatat},
    };
    use sha2::{Digest, Sha256};

    use super::materialize;

    const MAX_LIST_BYTES: u64 = 16 * 1024 * 1024;
    const MAX_ENTRIES: usize = 100_000;
    const MAX_BYTES: u64 = 1024 * 1024 * 1024;
    const ROOT: &str = "candidate_git_root_required";
    const ENUMERATION: &str = "candidate_enumeration_failed";
    const LIMIT: &str = "candidate_limit_exceeded";
    const UNSUPPORTED: &str = "candidate_entry_unsupported";
    const READ: &str = "candidate_read_failed";

    pub(crate) fn fingerprint(root: &Path) -> Result<String, &'static str> {
        observe(root, None, None)
    }

    /// Copy the observed worktree bytes into an empty, private directory.
    /// On failure the caller must discard the partially populated directory.
    pub(crate) fn snapshot(root: &Path, dest: &Path) -> Result<String, &'static str> {
        observe(root, Some(dest), None)
    }

    // Missing tracked files are absent from both review snapshots, but the
    // live index still names them. Refuse a future file/directory conflict
    // or an over-limit union before applying any edits to the original.
    pub(crate) fn check_layout<'a>(
        root: &Path,
        paths: impl Iterator<Item = &'a Path>,
    ) -> Result<(), &'static str> {
        let index = inventory(root, false)?;
        let mut combined = BTreeSet::new();
        for row in index.split_inclusive(|b| *b == 0) {
            let (_, path) = parse(row.strip_suffix(&[0]).ok_or(ENUMERATION)?)?;
            combined.insert(Path::new(std::ffi::OsStr::from_bytes(path)));
        }
        let mut size = index.len() as u64;
        for path in paths {
            if combined.insert(path) {
                size += path.as_os_str().len() as u64 + 3;
            }
        }
        if combined.len() > MAX_ENTRIES || size > MAX_LIST_BYTES {
            return Err(LIMIT);
        }
        for (parent, path) in combined.iter().zip(combined.iter().skip(1)) {
            if path.starts_with(parent) {
                return Err("candidate_index_path_conflict");
            }
        }
        Ok(())
    }

    // A patch editing ignore rules can expose unrelated files of arbitrary
    // size. Hash the live index and exactly the known worktree paths instead.
    pub(crate) fn pinned_fingerprint<'a>(
        root: &Path,
        paths: impl Iterator<Item = &'a Path>,
    ) -> Result<String, &'static str> {
        let mut names: BTreeSet<_> = paths.map(|p| p.as_os_str().as_bytes()).collect();
        let mut rows = inventory(root, false)?;
        for row in rows.split_inclusive(|b| *b == 0) {
            let (_, path) = parse(row.strip_suffix(&[0]).ok_or(ENUMERATION)?)?;
            names.remove(path);
        }
        for path in names {
            rows.extend_from_slice(b"? ");
            rows.extend_from_slice(path);
            rows.push(0);
        }
        observe(root, None, Some(rows))
    }

    fn observe(
        root: &Path,
        dest: Option<&Path>,
        pinned: Option<Vec<u8>>,
    ) -> Result<String, &'static str> {
        let directory =
            open(root, flags() | OFlag::O_DIRECTORY, Mode::empty()).map_err(|_| ROOT)?;
        let directory = File::from(directory);
        let marker = kind(&directory, b".git").map_err(|_| ROOT)?;
        if !matches!(marker, SFlag::S_IFREG | SFlag::S_IFDIR) {
            return Err(ROOT);
        }
        let target = dest
            .map(|path| materialize::start(&directory, path))
            .transpose()?;
        let records = match pinned {
            Some(rows) => rows,
            None => inventory(root, true)?,
        };
        let mut hash = Sha256::new_with_prefix(b"forge-agent-candidate/v1\0");
        let mut remaining = MAX_BYTES;
        for (i, row) in records.split_inclusive(|b| *b == 0).enumerate() {
            if i >= MAX_ENTRIES {
                return Err(LIMIT);
            }
            let (tracked, path) = parse(row.strip_suffix(&[0]).ok_or(ENUMERATION)?)?;
            // The NUL-terminated row includes the path and, for tracked paths,
            // the index mode and object ID, even when the file is now absent.
            hash.update(row);
            hash_entry(
                &directory,
                path,
                tracked,
                &mut hash,
                &mut remaining,
                target.as_ref(),
            )?;
        }
        let before = directory.metadata().map_err(|_| READ)?;
        let after = fs::symlink_metadata(root).map_err(|_| READ)?;
        if (before.dev(), before.ino()) != (after.dev(), after.ino()) {
            return Err(READ);
        }
        if let Some((path, target)) = dest.zip(target) {
            materialize::verify(&directory, &target, path)?;
        }
        Ok(format!("{:x}", hash.finalize()))
    }

    fn inventory(root: &Path, include_untracked: bool) -> Result<Vec<u8>, &'static str> {
        let mut git = Command::new("git");
        git.current_dir(root).env_clear();
        // Preserve the user's standard ignore rules, never ambient Git overrides.
        for key in ["PATH", "HOME", "XDG_CONFIG_HOME"] {
            if let Some(value) = std::env::var_os(key) {
                git.env(key, value);
            }
        }
        git.env("GIT_OPTIONAL_LOCKS", "0")
            .env("GIT_TERMINAL_PROMPT", "0")
            .env("GIT_ALLOW_PROTOCOL", "")
            .args(["--git-dir=.git", "--work-tree=.", "--no-pager"])
            .args([
                "-c",
                "core.fsmonitor=false",
                "-c",
                "core.untrackedCache=false",
            ])
            .args(["-c", "core.hooksPath=/dev/null"])
            .args(["ls-files", "-z", "-t", "--stage", "--cached"]);
        if include_untracked {
            git.args(["--others", "--exclude-standard"]);
        }
        let mut child = git
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|_| ENUMERATION)?;
        let result = collect(&mut child);
        if result.is_err() {
            let _ = child.kill();
            let _ = child.wait();
        }
        result
    }

    fn collect(child: &mut Child) -> Result<Vec<u8>, &'static str> {
        let stdout = child.stdout.take().ok_or(ENUMERATION)?;
        let mut stderr = child.stderr.take().ok_or(ENUMERATION)?;
        fcntl(&stdout, FcntlArg::F_SETFL(OFlag::O_NONBLOCK)).map_err(|_| ENUMERATION)?;
        fcntl(&stderr, FcntlArg::F_SETFL(OFlag::O_NONBLOCK)).map_err(|_| ENUMERATION)?;
        let mut output = stdout.take(MAX_LIST_BYTES + 1);
        let mut bytes = Vec::new();
        let start = Instant::now();
        while start.elapsed() < Duration::from_secs(30) {
            let status = child.try_wait().map_err(|_| ENUMERATION)?;
            // Git can exit successfully after warning about unreadable directories.
            let errors_closed = match stderr.read(&mut [0]) {
                Ok(0) => true,
                Err(e) if e.kind() == io::ErrorKind::WouldBlock => false,
                _ => return Err(ENUMERATION),
            };
            let output_closed = match output.read_to_end(&mut bytes) {
                Ok(_) if output.limit() == 0 => return Err(LIMIT),
                Ok(_) => true,
                Err(e) if e.kind() == io::ErrorKind::WouldBlock => false,
                Err(_) => return Err(ENUMERATION),
            };
            // Concurrent fork/exec can keep a writer open briefly after Git
            // exits. Require both EOFs within the same bounded deadline.
            if let Some(status) = status.filter(|_| errors_closed && output_closed) {
                return status.success().then_some(bytes).ok_or(ENUMERATION);
            }
            thread::sleep(Duration::from_millis(2));
        }
        Err(ENUMERATION)
    }

    // -t disambiguates untracked filenames which themselves look like index
    // records. Split just the first tab, preserving all raw filename bytes.
    fn parse(row: &[u8]) -> Result<(bool, &[u8]), &'static str> {
        match row {
            [b'?', b' ', path @ ..] => Ok((false, path)),
            [b'H' | b'S', b' ', entry @ ..] => {
                let mut parts = entry.splitn(2, |b| *b == b'\t');
                let fields = parts.next().ok_or(ENUMERATION)?;
                let path = parts.next().ok_or(ENUMERATION)?;
                let mut fields = fields.split(|b| *b == b' ');
                if !matches!(fields.next(), Some(b"100644" | b"100755" | b"120000"))
                    || !fields.next().is_some_and(|oid| {
                        matches!(oid.len(), 40 | 64) && oid.iter().all(u8::is_ascii_hexdigit)
                    })
                    || fields.next() != Some(b"0")
                    || fields.next().is_some()
                {
                    return Err(UNSUPPORTED);
                }
                Ok((true, path))
            }
            _ => Err(UNSUPPORTED),
        }
    }

    fn flags() -> OFlag {
        OFlag::O_RDONLY | OFlag::O_CLOEXEC | OFlag::O_NOFOLLOW | OFlag::O_NONBLOCK
    }

    fn kind(parent: &File, leaf: &[u8]) -> Result<SFlag, Errno> {
        let stat = fstatat(parent, leaf, AtFlags::AT_SYMLINK_NOFOLLOW)?;
        Ok(SFlag::from_bits_truncate(stat.st_mode) & SFlag::S_IFMT)
    }

    fn hash_entry(
        root: &File,
        path: &[u8],
        tracked: bool,
        hash: &mut Sha256,
        remaining: &mut u64,
        dest: Option<&File>,
    ) -> Result<(), &'static str> {
        let mut parts = path.split(|b| *b == b'/');
        if parts.clone().any(|p| {
            matches!(p, b"" | b"." | b".." | b".git")
                || (dest.is_some() && p.eq_ignore_ascii_case(b".git"))
        }) {
            return Err(UNSUPPORTED);
        }
        let leaf = parts.next_back().ok_or(UNSUPPORTED)?;
        let mut parent = None;
        for part in parts {
            let dir = parent.as_ref().unwrap_or(root);
            match openat(dir, part, flags() | OFlag::O_DIRECTORY, Mode::empty()) {
                Ok(fd) => parent = Some(File::from(fd)),
                Err(Errno::ENOENT) if tracked => {
                    hash.update(b"D");
                    return Ok(());
                }
                Err(_) => return Err(READ),
            }
        }
        let parent = parent.as_ref().unwrap_or(root);
        match kind(parent, leaf) {
            Ok(SFlag::S_IFREG) => {
                hash_file(parent, leaf, hash, remaining, dest.map(|d| (d, path)))?;
            }
            Ok(SFlag::S_IFLNK) if dest.is_none() => {
                let target = readlinkat(parent, leaf).map_err(|_| READ)?;
                let bytes = target.as_bytes();
                let size = bytes.len() as u64;
                *remaining = remaining.checked_sub(size).ok_or(LIMIT)?;
                hash.update(b"L");
                hash.update(size.to_be_bytes());
                hash.update(bytes);
            }
            Err(Errno::ENOENT) if tracked => hash.update(b"D"),
            Err(_) => return Err(READ),
            Ok(_) => return Err(UNSUPPORTED),
        }
        Ok(())
    }

    fn hash_file(
        parent: &File,
        leaf: &[u8],
        hash: &mut Sha256,
        remaining: &mut u64,
        dest: Option<(&File, &[u8])>,
    ) -> Result<(), &'static str> {
        let file = File::from(openat(parent, leaf, flags(), Mode::empty()).map_err(|_| READ)?);
        let before = file.metadata().map_err(|_| READ)?;
        if !before.is_file()
            || (dest.is_some() && (before.nlink() != 1 || before.mode() & 0o7000 != 0))
        {
            return Err(UNSUPPORTED);
        }
        *remaining = remaining.checked_sub(before.len()).ok_or(LIMIT)?;
        hash.update(b"F");
        hash.update((before.mode() & 0o111).to_be_bytes());
        hash.update(before.len().to_be_bytes());
        let mut input = (&file).take(before.len() + 1);
        let n = match dest {
            Some((dir, path)) => materialize::copy(dir, path, before.mode(), &mut input, hash)?,
            None => io::copy(&mut input, hash).map_err(|_| READ)?,
        };
        let after = file.metadata().map_err(|_| READ)?;
        if n != before.len()
            || before.len() != after.len()
            || before.ctime() != after.ctime()
            || before.ctime_nsec() != after.ctime_nsec()
            || (dest.is_some() && (after.nlink() != 1 || before.mode() != after.mode()))
        {
            return Err(READ);
        }
        Ok(())
    }
}

#[cfg(all(test, unix))]
mod tests;
