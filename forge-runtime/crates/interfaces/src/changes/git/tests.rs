use super::*;
use std::{
    ffi::OsStr,
    os::unix::{
        ffi::OsStrExt,
        fs::{PermissionsExt, symlink},
    },
};
use tempfile::{TempDir, tempdir};

fn snapshots() -> TempDir {
    let dir = tempdir().unwrap();
    for side in ["before", "after"] {
        fs::create_dir(dir.path().join(side)).unwrap();
    }
    dir
}

fn repository() -> TempDir {
    let root = tempdir().unwrap();
    initialize(root.path()).unwrap();
    root
}

fn git_output(root: &Path, args: &[&str]) -> Vec<u8> {
    let mut cmd = git(root);
    cmd.args(args);
    let (code, bytes) = process::run(cmd, &[]).unwrap();
    assert_eq!(code, 0);
    bytes
}

#[test]
fn private_baseline_commits_ignored_files_without_normalizing_contents() {
    let original = repository();
    let index = original.path().join(".git/index");
    let saved = fs::read(&index).unwrap();
    let copy = original.path().join("nested");
    fs::create_dir(&copy).unwrap();
    fs::write(copy.join(".gitignore"), b"ignored\n").unwrap();
    fs::write(copy.join(".gitattributes"), b"* text eol=lf ident\n").unwrap();
    let data = b"$Id: exact $\r\n";
    fs::write(copy.join("ignored"), data).unwrap();
    initialize(&copy).unwrap();
    assert_eq!(git_output(&copy, &["show", "HEAD:ignored"]), data);
    assert!(git_output(&copy, &["status", "--porcelain"]).is_empty());
    assert!(initialize(&copy).is_err());
    assert_eq!(fs::read(index).unwrap(), saved);
}

#[test]
fn round_trip_binary_mode_empty_files_and_unquoted_raw_names_preserves_index() {
    let snapshots = snapshots();
    let before = snapshots.path().join("before");
    let after = snapshots.path().join("after");
    let repo = tempdir().unwrap();
    let root = repo.path();
    for tree in [&before, &after, root] {
        fs::write(tree.join("script"), b"run").unwrap();
        fs::write(tree.join("old empty"), b"").unwrap();
        fs::write(tree.join("binary"), b"\0old\xff").unwrap();
    }
    initialize(root).unwrap();
    let index = fs::read(root.join(".git/index")).unwrap();
    let raw = OsStr::from_bytes(b"a\tb\nc\xff");
    fs::set_permissions(after.join("script"), fs::Permissions::from_mode(0o755)).unwrap();
    fs::remove_file(after.join("old empty")).unwrap();
    fs::write(after.join("新 文件"), b"").unwrap();
    fs::write(after.join(raw), b"added").unwrap();
    fs::write(after.join("binary"), b"\0new\xfe").unwrap();
    let diff = patch(snapshots.path()).unwrap();
    assert_eq!(patch(snapshots.path()).unwrap(), diff);
    apply(root, &diff, false).unwrap();
    assert!(!root.join("old empty").exists());
    assert_eq!(fs::read(root.join("新 文件")).unwrap(), b"");
    assert_eq!(fs::read(root.join(raw)).unwrap(), b"added");
    assert_eq!(fs::read(root.join("binary")).unwrap(), b"\0new\xfe");
    assert_ne!(
        root.join("script").metadata().unwrap().permissions().mode() & 0o100,
        0
    );
    apply(root, &diff, true).unwrap();
    assert_eq!(fs::read(root.join("old empty")).unwrap(), b"");
    assert!(!root.join("新 文件").exists());
    assert!(!root.join(raw).exists());
    assert_eq!(fs::read(root.join("binary")).unwrap(), b"\0old\xff");
    assert_eq!(
        root.join("script").metadata().unwrap().permissions().mode() & 0o100,
        0
    );
    assert_eq!(fs::read(root.join(".git/index")).unwrap(), index);
}

#[test]
fn local_filters_attributes_and_whitespace_overrides_are_inert() {
    let repo = repository();
    let root = repo.path();
    git_output(root, &["config", "apply.ignoreWhitespace", "change"]);
    git_output(
        root,
        &["config", "filter.example.clean", "touch invoked && cat"],
    );
    git_output(
        root,
        &["config", "filter.example.smudge", "touch invoked && cat"],
    );
    fs::remove_file(root.join(".git/info/attributes")).unwrap();
    fs::write(
        root.join(".gitattributes"),
        b"* text eol=crlf filter=example\n",
    )
    .unwrap();
    let snapshots = snapshots();
    let old = b"a b\nold\n";
    let new = b"a b\nnew  \n";
    let file = root.join("text");
    fs::write(snapshots.path().join("before/text"), old).unwrap();
    fs::write(snapshots.path().join("after/text"), new).unwrap();
    let diff = patch(snapshots.path()).unwrap();
    fs::write(&file, b"a  b\nold\n").unwrap();
    assert!(apply(root, &diff, false).is_err());
    fs::write(&file, old).unwrap();
    apply(root, &diff, false).unwrap();
    assert_eq!(fs::read(&file).unwrap(), new);
    apply(root, &diff, true).unwrap();
    assert_eq!(fs::read(&file).unwrap(), old);
    assert!(!root.join("invoked").exists());
}

#[test]
fn existing_ignored_destination_blocks_otherwise_valid_hunks_in_both_directions() {
    let repo = repository();
    let root = repo.path();
    let snapshots = snapshots();
    fs::write(root.join(".gitignore"), b"ignored\n").unwrap();
    fs::write(root.join("ignored"), b"keep").unwrap();
    for reverse in [false, true] {
        let (pre, post) = if reverse {
            ("after", "before")
        } else {
            ("before", "after")
        };
        let source = snapshots.path().join(pre);
        let dest = snapshots.path().join(post);
        fs::write(source.join("a"), b"old").unwrap();
        fs::write(dest.join("a"), b"new").unwrap();
        fs::write(dest.join("ignored"), b"replace").unwrap();
        fs::write(root.join("a"), b"old").unwrap();
        let diff = patch(snapshots.path()).unwrap();
        assert!(apply(root, &diff, reverse).is_err());
        assert_eq!(fs::read(root.join("a")).unwrap(), b"old");
        assert_eq!(fs::read(root.join("ignored")).unwrap(), b"keep");
        fs::remove_file(dest.join("ignored")).unwrap();
    }
}

#[test]
fn reject_parent_and_leaf_symlinks_even_when_the_target_is_missing() {
    let repo = repository();
    let external = tempdir().unwrap();
    let snapshots = snapshots();
    let sub = snapshots.path().join("after/sub");
    fs::create_dir(&sub).unwrap();
    fs::write(sub.join("file"), b"added").unwrap();
    let diff = patch(snapshots.path()).unwrap();
    let link = repo.path().join("sub");
    symlink(external.path(), &link).unwrap();
    assert!(apply(repo.path(), &diff, false).is_err());
    fs::remove_file(&link).unwrap();
    fs::create_dir(&link).unwrap();
    symlink(external.path().join("file"), link.join("file")).unwrap();
    assert!(apply(repo.path(), &diff, false).is_err());
    assert!(!external.path().join("file").exists());
}

#[test]
fn reject_traversal_repository_metadata_and_link_creation() {
    let repo = repository();
    let root = repo.path();
    let snapshots = snapshots();
    fs::write(snapshots.path().join("after/target"), b"test\n").unwrap();
    let diff = String::from_utf8(patch(snapshots.path()).unwrap()).unwrap();
    for unsafe_name in ["../escape", "missing/../../escape", ".git/x", "sub/.GiT/x"] {
        let malicious = diff.replace("target", unsafe_name);
        assert!(apply(root, malicious.as_bytes(), false).is_err());
    }
    let symlink = diff.replace("100644", "120000");
    assert!(apply(root, symlink.as_bytes(), false).is_err());
    assert!(!root.join(".git/x").exists());
    assert!(!root.join("sub").exists());
    assert!(root.join("target").symlink_metadata().is_err());
}

#[test]
fn empty_and_large_patches_round_trip_and_oversize_input_is_rejected() {
    let repo = repository();
    let root = repo.path();
    let snapshots = snapshots();
    assert!(patch(snapshots.path()).unwrap().is_empty());
    apply(root, &[], true).unwrap();
    let data = b"unmodified whitespace  \n".repeat(16_384);
    fs::write(snapshots.path().join("after/large"), &data).unwrap();
    let diff = patch(snapshots.path()).unwrap();
    assert!(diff.len() > 256 * 1024);
    apply(root, &diff, false).unwrap();
    assert_eq!(fs::read(root.join("large")).unwrap(), data);
    apply(root, &diff, true).unwrap();
    assert!(!root.join("large").exists());
    assert_eq!(apply(root, &vec![0; MAX_PATCH + 1], false), Err(LIMIT));
}
