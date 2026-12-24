use std::{
    ffi::OsStr,
    fs,
    io::Write,
    os::unix::{
        ffi::OsStrExt,
        fs::{MetadataExt, PermissionsExt, symlink},
    },
    path::Path,
    process::{Command, Stdio},
};

use super::{fingerprint, materialize, snapshot};
use tempfile::{TempDir, tempdir};

fn git(root: &Path, args: &[&str]) {
    git_input(root, args, b"");
}

fn git_input(root: &Path, args: &[&str], input: &[u8]) {
    let mut child = Command::new("git")
        .current_dir(root)
        .env_clear()
        .env("PATH", std::env::var_os("PATH").unwrap())
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .args(args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    child.stdin.take().unwrap().write_all(input).unwrap();
    let output = child.wait_with_output().unwrap();
    assert!(output.status.success(), "{output:?}");
}

fn repository() -> TempDir {
    let directory = tempdir().unwrap();
    git(directory.path(), &["init", "-q", "--template="]);
    git(
        directory.path(),
        &["config", "core.excludesFile", "/dev/null"],
    );
    directory
}

#[test]
fn rejects_nested_paths_and_linked_git_markers_but_accepts_unborn_roots() {
    let directory = repository();
    let root = directory.path();
    let digest = fingerprint(root).unwrap();
    assert_eq!(digest.len(), 64);
    assert!(
        digest
            .bytes()
            .all(|b| b.is_ascii_hexdigit() && !b.is_ascii_uppercase())
    );
    let nested = root.join("nested");
    fs::create_dir(&nested).unwrap();
    assert_eq!(fingerprint(&nested), Err("candidate_git_root_required"));
    symlink(root.join(".git"), nested.join(".git")).unwrap();
    assert_eq!(fingerprint(&nested), Err("candidate_git_root_required"));
}

#[test]
fn staged_and_unstaged_content_deletions_and_executable_bits_are_bound() {
    let directory = repository();
    let root = directory.path();
    let file = root.join("src/data");
    fs::create_dir(root.join("src")).unwrap();
    fs::write(&file, b"old\0").unwrap();
    // Make the initial index stat distinct even when both same-size writes
    // happen within one filesystem timestamp tick. This lets the second
    // git add reliably exercise a *different* staged object.
    fs::File::open(&file)
        .unwrap()
        .set_modified(std::time::UNIX_EPOCH + std::time::Duration::from_secs(1))
        .unwrap();
    git(root, &["add", "src"]);
    let index = fs::read(root.join(".git/index")).unwrap();
    let old = fingerprint(root).unwrap();
    fs::write(&file, b"new\0").unwrap();
    let unstaged = fingerprint(root).unwrap();
    assert_ne!(old, unstaged);
    assert_eq!(index, fs::read(root.join(".git/index")).unwrap());
    git(root, &["add", "src"]);
    let staged = fingerprint(root).unwrap();
    assert_ne!(staged, unstaged);
    fs::write(&file, b"old\0").unwrap();
    assert_ne!(old, fingerprint(root).unwrap());
    fs::write(&file, b"new\0").unwrap();
    assert_eq!(staged, fingerprint(root).unwrap());
    fs::set_permissions(&file, fs::Permissions::from_mode(0o755)).unwrap();
    let executable = fingerprint(root).unwrap();
    assert_ne!(executable, staged);
    fs::remove_file(&file).unwrap();
    let deleted = fingerprint(root).unwrap();
    assert_ne!(executable, deleted);
    fs::remove_dir(root.join("src")).unwrap();
    assert_eq!(deleted, fingerprint(root).unwrap());
    git(root, &["add", "-u"]);
    assert_ne!(deleted, fingerprint(root).unwrap());
}

#[test]
fn untracked_names_are_raw_bytes_and_ignored_files_are_excluded() {
    let directory = repository();
    let root = directory.path();
    fs::write(root.join(".gitignore"), "ignored\n").unwrap();
    let base = fingerprint(root).unwrap();
    fs::write(root.join("ignored"), "generated").unwrap();
    assert_eq!(base, fingerprint(root).unwrap());
    let tricky = root.join(format!("100644 {} 0\tother\nfile", "1".repeat(40)));
    fs::write(&tricky, "first").unwrap();
    let first = fingerprint(root).unwrap();
    assert_ne!(first, base);
    fs::write(&tricky, "other").unwrap();
    let second = fingerprint(root).unwrap();
    assert_ne!(first, second);
    fs::rename(&tricky, root.join("other\nfile")).unwrap();
    assert_ne!(second, fingerprint(root).unwrap());
    git(root, &["add", "."]);
    assert!(fingerprint(root).is_ok());
}

#[test]
fn symlink_text_is_bound_without_reading_the_target_or_traversing_linked_parents() {
    let directory = repository();
    let root = directory.path();
    let external = tempdir().unwrap();
    let target = external.path().join("file");
    fs::write(&target, "outside").unwrap();
    let link = root.join("link");
    symlink(&target, &link).unwrap();
    git(root, &["add", "link"]);
    let first = fingerprint(root).unwrap();
    fs::write(&target, "changed").unwrap();
    assert_eq!(first, fingerprint(root).unwrap());
    fs::remove_file(&link).unwrap();
    symlink("dangling", &link).unwrap();
    assert_ne!(first, fingerprint(root).unwrap());
    fs::create_dir(root.join("src")).unwrap();
    fs::write(root.join("src/file"), "inside").unwrap();
    git(root, &["add", "src"]);
    fs::rename(root.join("src"), root.join("moved")).unwrap();
    symlink(external.path(), root.join("src")).unwrap();
    assert!(fingerprint(root).is_err());
}

#[test]
fn rejects_oversize_files_and_gitlinks_even_when_not_checked_out() {
    let directory = repository();
    let root = directory.path();
    let file = root.join("sparse");
    fs::File::create(&file)
        .unwrap()
        .set_len((1 << 30) + 1)
        .unwrap();
    assert_eq!(fingerprint(root), Err("candidate_limit_exceeded"));
    fs::remove_file(&file).unwrap();
    let gitlink = format!("160000,{},sub", "1".repeat(40));
    git(root, &["update-index", "--add", "--cacheinfo", &gitlink]);
    assert_eq!(fingerprint(root), Err("candidate_entry_unsupported"));
}

#[test]
fn rejects_fifo_replacement_and_unmerged_index_entries() {
    let directory = repository();
    let root = directory.path();
    let file = root.join("data");
    fs::write(&file, b"regular").unwrap();
    git(root, &["add", "data"]);
    fs::remove_file(&file).unwrap();
    nix::unistd::mkfifo(&file, nix::sys::stat::Mode::S_IRUSR).unwrap();
    assert_eq!(fingerprint(root), Err("candidate_entry_unsupported"));
    fs::remove_file(&file).unwrap();
    assert!(fingerprint(root).is_ok());
    let conflict = format!(
        "100644 {} 2\tconflict\n100644 {} 3\tconflict\n",
        "1".repeat(40),
        "2".repeat(40)
    );
    git_input(root, &["update-index", "--index-info"], conflict.as_bytes());
    assert_eq!(fingerprint(root), Err("candidate_entry_unsupported"));
}

#[test]
fn inventory_larger_than_a_pipe_is_never_silently_truncated() {
    let directory = repository();
    let root = directory.path();
    let mut records = Vec::new();
    for i in 0..4096 {
        writeln!(records, "100644 {}\tfile-{i:04}", "1".repeat(40)).unwrap();
    }
    git_input(root, &["update-index", "--index-info"], &records);
    let digest = fingerprint(root).unwrap();
    fs::write(root.join("file-4095"), "last").unwrap();
    assert_ne!(digest, fingerprint(root).unwrap());
}

#[test]
fn snapshot_copies_worktree_bytes_with_index_digest_and_raw_names() {
    let repository = repository();
    let root = repository.path();
    let target = tempdir().unwrap();
    let dest = target.path();
    fs::set_permissions(dest, fs::Permissions::from_mode(0o700)).unwrap();
    fs::create_dir(root.join("src")).unwrap();
    let file = root.join("src/run");
    fs::write(&file, b"staged").unwrap();
    fs::write(root.join("gone"), b"removed").unwrap();
    git(root, &["add", "src", "gone"]);
    let index = fs::read(root.join(".git/index")).unwrap();
    fs::write(root.join(".gitignore"), "src/run\nignored\n").unwrap();
    fs::write(root.join("ignored"), b"omit").unwrap();
    fs::remove_file(root.join("gone")).unwrap();
    fs::write(&file, b"dirty\0bytes").unwrap();
    fs::set_permissions(&file, fs::Permissions::from_mode(0o751)).unwrap();
    let raw = OsStr::from_bytes(b"src/raw\xff\t\n");
    let content = vec![7; 16_385];
    fs::write(root.join(raw), &content).unwrap();

    let expected = fingerprint(root).unwrap();
    assert_eq!(snapshot(root, dest).unwrap(), expected);
    assert_eq!(fingerprint(root).unwrap(), expected);
    assert_eq!(fs::read(root.join(".git/index")).unwrap(), index);
    let copy = dest.join("src/run");
    assert_eq!(fs::read(&copy).unwrap(), b"dirty\0bytes");
    assert_eq!(fs::metadata(&copy).unwrap().mode() & 0o777, 0o751);
    assert_eq!(fs::read(dest.join(raw)).unwrap(), content);
    for omitted in [".git", "gone", "ignored"] {
        assert!(!dest.join(omitted).exists());
    }
    fs::write(copy, b"changed copy").unwrap();
    assert_eq!(fs::read(file).unwrap(), b"dirty\0bytes");
}

#[test]
fn snapshot_rejects_links_and_special_modes_without_changing_fingerprinting() {
    let repository = repository();
    let root = repository.path();
    let target = tempdir().unwrap();
    let outside = tempdir().unwrap();
    let original = outside.path().join("data");
    fs::write(&original, b"external").unwrap();
    let linked = root.join("link");
    symlink(&original, &linked).unwrap();
    git(root, &["add", "link"]);
    assert!(fingerprint(root).is_ok());
    assert_eq!(
        snapshot(root, target.path()),
        Err("candidate_entry_unsupported")
    );
    fs::remove_file(&linked).unwrap();
    fs::hard_link(&original, &linked).unwrap();
    git(root, &["add", "link"]);
    assert!(fingerprint(root).is_ok());
    assert_eq!(
        snapshot(root, target.path()),
        Err("candidate_entry_unsupported")
    );
    assert!(!target.path().join("link").exists());
    fs::remove_file(&linked).unwrap();
    fs::write(&linked, b"ordinary").unwrap();
    fs::set_permissions(&linked, fs::Permissions::from_mode(0o4755)).unwrap();
    assert!(fingerprint(root).is_ok());
    assert_eq!(
        snapshot(root, target.path()),
        Err("candidate_entry_unsupported")
    );
}

#[test]
fn snapshot_refuses_nested_nonempty_and_linked_destinations() {
    let repository = repository();
    let root = repository.path();
    let target = tempdir().unwrap();
    let dest = target.path().join("work");
    fs::create_dir(&dest).unwrap();
    fs::write(root.join("file"), "source").unwrap();
    fs::create_dir(root.join("nested")).unwrap();
    assert!(snapshot(root, &root.join("nested")).is_err());
    assert!(!root.join("nested/file").exists());
    let linked = target.path().join("linked");
    symlink(target.path(), &linked).unwrap();
    assert!(snapshot(root, &linked.join("work")).is_err());
    assert!(!dest.join("file").exists());
    fs::write(dest.join("file"), "existing").unwrap();
    assert!(snapshot(root, &dest).is_err());
    assert_eq!(fs::read(dest.join("file")).unwrap(), b"existing");
}

#[test]
fn snapshot_never_overwrites_or_follows_entries_added_after_setup() {
    let root = tempdir().unwrap();
    let target = tempdir().unwrap();
    let dir = materialize::start(&fs::File::open(root.path()).unwrap(), target.path()).unwrap();
    fs::write(target.path().join("file"), "existing").unwrap();
    symlink(root.path(), target.path().join("dir")).unwrap();
    for path in [b"file".as_slice(), b"dir/file"] {
        let mut input = "replacement".as_bytes();
        let mut digest = sha2::Sha256::default();
        assert!(materialize::copy(&dir, path, 0o600, &mut input, &mut digest).is_err());
    }
    assert_eq!(fs::read(target.path().join("file")).unwrap(), b"existing");
    assert!(!root.path().join("file").exists());
}
