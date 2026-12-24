use super::*;
use std::os::unix::fs::MetadataExt;

#[test]
fn show_recovers_from_an_interrupted_preview_without_discarding_the_old_copy() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    fs::write(workspace.join("note.txt"), REVIEW_NOTE).unwrap();
    let digest = fixture.review(&id);
    let checkpoint = workspace.parent().unwrap();
    let interrupted = checkpoint.join("after");
    fs::create_dir(&interrupted).unwrap();
    fs::write(interrupted.join("note.txt"), "partial\n").unwrap();

    assert_eq!(fixture.review(&id), digest);
    assert!(!interrupted.exists());
    let parked = fs::read_dir(checkpoint)
        .unwrap()
        .map(|entry| entry.unwrap().path())
        .find(|path| {
            path.file_name()
                .unwrap()
                .to_string_lossy()
                .starts_with("interrupted-")
        })
        .expect("previous snapshot retained");
    assert_eq!(read(&parked, "note.txt"), "partial\n");
    fixture.assert_unapplied();
}

#[test]
fn hiding_a_file_in_the_private_index_cannot_turn_it_into_a_deletion() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    git(&workspace, &["rm", "--cached", "note.txt"]);
    fs::write(workspace.join(".gitignore"), "cache.txt\nnote.txt\n").unwrap();
    assert_eq!(read(&workspace, "note.txt"), USER_NOTE);
    let output = fixture.changes(&["show", &id, "--patch"]);
    assert!(!output.status.success());
    assert!(output.stdout.is_empty());
    let error: Value = serde_json::from_slice(&output.stderr).unwrap();
    assert_eq!(error["code"], "review_file_hidden_by_index");
    fixture.assert_unapplied();
}

#[test]
fn human_preview_exposes_crlf_only_changes_and_json_preserves_the_bytes() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    fs::write(workspace.join("obsolete.txt"), "old\r\n").unwrap();
    let output = isolated(env!("CARGO_BIN_EXE_forge-runtime"))
        .env("HOME", fixture.state.path())
        .arg("--state-dir")
        .arg(fixture.state.path())
        .arg("-C")
        .arg(fixture.project.path())
        .args(["changes", "show", &id, "--patch"])
        .output()
        .unwrap();
    assert_success(&output);
    let preview = String::from_utf8(output.stdout).unwrap();
    assert!(preview.contains("-old\n+old\\r\n"), "{preview:?}");
    let row = fixture.receipt(&["show", &id, "--patch"], "pending");
    assert!(text_field(&row, &["patch"]).contains("-old\n+old\r\n"));
}

#[test]
fn unignoring_an_oversized_file_still_allows_apply_and_undo() {
    let fixture = Fixture::new();
    let root = fixture.project.path();
    let original = "cache.txt\n/large\n";
    fs::write(root.join(".gitignore"), original).unwrap();
    let large = root.join("large");
    let size = (1_u64 << 30) + 1;
    let handle = fs::File::create(&large).unwrap();
    handle.set_len(size).unwrap();
    let inode = handle.metadata().unwrap().ino();
    let assert_untouched = || {
        let current = fs::metadata(&large).unwrap();
        assert_eq!(current.ino(), inode);
        assert_eq!(current.len(), size);
        fixture.assert_unapplied();
    };
    let (id, workspace) = fixture.start();
    assert!(!workspace.join("large").exists());
    let changed = "cache.txt\ndraft.txt\n";
    fs::write(workspace.join(".gitignore"), changed).unwrap();
    let digest = fixture.review(&id);

    fixture.receipt(&["apply", &id, "--confirm", &digest], "applied");
    assert_eq!(read(root, ".gitignore"), changed);
    assert_untouched();
    // The new rule must not hide drift on an untracked file from the original snapshot.
    fs::write(root.join("draft.txt"), "later\n").unwrap();
    fixture.rejected(&["undo", &id, "--confirm", &digest]);
    assert_eq!(read(root, "draft.txt"), "later\n");
    assert_eq!(read(root, ".gitignore"), changed);
    fs::write(root.join("draft.txt"), "user-draft\n").unwrap();
    fixture.receipt(&["undo", &id, "--confirm", &digest], "undone");
    assert_eq!(read(root, ".gitignore"), original);
    assert_untouched();
}

#[test]
fn a_large_checkpoint_directory_returns_a_bounded_list_with_a_truncation_marker() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    let folder = workspace.parent().unwrap().parent().unwrap();
    for index in 0..1025 {
        let name = format!("cp-{index:032x}");
        if name != id {
            fs::create_dir(folder.join(name)).unwrap();
        }
    }
    let output = fixture.changes(&["list"]);
    assert_success(&output);
    let rows = parse_jsonl(&output);
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0]["truncated"], true);
    assert_eq!(rows[0]["checkpoints"].as_array().unwrap().len(), 1024);
    fixture.receipt(&["show", &id], "pending");
}

#[test]
fn a_staged_but_deleted_file_blocks_an_incompatible_path_before_writes() {
    for (staged, proposed) in [("src", "src/main"), ("src/main", "src")] {
        let mut fixture = Fixture::new();
        let root = fixture.project.path();
        let missing = root.join(staged);
        fs::create_dir_all(missing.parent().unwrap()).unwrap();
        fs::write(&missing, "staged\n").unwrap();
        git(root, &["add", staged]);
        fs::remove_file(&missing).unwrap();
        if staged == "src/main" {
            fs::remove_dir(root.join("src")).unwrap();
        }
        fixture.index = fs::read(root.join(".git/index")).unwrap();

        let (id, workspace) = fixture.start();
        let addition = workspace.join(proposed);
        fs::create_dir_all(addition.parent().unwrap()).unwrap();
        fs::write(addition, "proposed\n").unwrap();
        fs::write(workspace.join(NEW_FILE), "unrelated\n").unwrap();
        let digest = fixture.review(&id);
        fixture.rejected(&["apply", &id, "--confirm", &digest]);
        assert!(!root.join("src").exists(), "index contains {staged}");
        fixture.assert_unapplied();
        assert_eq!(fixture.review(&id), digest);
    }
}

fn mode(path: &Path) -> u32 {
    fs::metadata(path).unwrap().mode() & 0o777
}

#[test]
fn renaming_the_only_file_preserves_the_parent_mode_in_both_directions() {
    let fixture = Fixture::new();
    let root = fixture.project.path();
    let lib = root.join("lib");
    fs::create_dir(&lib).unwrap();
    fs::set_permissions(&lib, fs::Permissions::from_mode(0o755)).unwrap();
    fs::write(lib.join("a"), "only file\n").unwrap();
    let (id, workspace) = fixture.start();
    fs::rename(workspace.join("lib/a"), workspace.join("lib/b")).unwrap();
    let digest = fixture.review(&id);

    fixture.receipt(&["apply", &id, "--confirm", &digest], "applied");
    assert_eq!(mode(&lib), 0o755);
    assert!(!lib.join("a").exists());
    assert_eq!(read(&lib, "b"), "only file\n");
    fixture.receipt(&["undo", &id, "--confirm", &digest], "undone");
    assert_eq!(mode(&lib), 0o755);
    assert_eq!(read(&lib, "a"), "only file\n");
    assert!(!lib.join("b").exists());
    fixture.assert_unapplied();
}

#[test]
fn apply_and_undo_preserve_existing_directories_and_remove_only_new_ones() {
    let fixture = Fixture::new();
    let root = fixture.project.path();
    let existing = [root.join("lib"), root.join("empty")];
    for dir in &existing {
        fs::create_dir(dir).unwrap();
        fs::set_permissions(dir, fs::Permissions::from_mode(0o755)).unwrap();
    }
    fs::write(root.join("lib/main"), "original\n").unwrap();
    let (id, workspace) = fixture.start();
    fs::remove_file(workspace.join("lib/main")).unwrap();
    for dir in ["empty", "new"] {
        fs::create_dir_all(workspace.join(dir)).unwrap();
        fs::write(workspace.join(dir).join("new"), "new\n").unwrap();
    }
    let digest = fixture.review(&id);
    fixture.receipt(&["apply", &id, "--confirm", &digest], "applied");
    assert!(!root.join("lib/main").exists());
    assert_eq!(read(root, "empty/new"), "new\n");
    assert_eq!(read(root, "new/new"), "new\n");
    for dir in &existing {
        assert!(dir.is_dir(), "missing after apply: {dir:?}");
        assert_eq!(mode(dir), 0o755);
    }

    fixture.receipt(&["undo", &id, "--confirm", &digest], "undone");
    for dir in &existing {
        assert!(dir.is_dir(), "missing after undo: {dir:?}");
        assert_eq!(mode(dir), 0o755);
    }
    assert_eq!(read(root, "lib/main"), "original\n");
    assert!(fs::read_dir(root.join("empty")).unwrap().next().is_none());
    assert!(!root.join("new").exists());
    fixture.assert_unapplied();
}

#[test]
fn candidate_read_write_permissions_cannot_change_the_confirmed_new_file_mode() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    let candidate = workspace.join(NEW_FILE);
    fs::write(&candidate, "new\n").unwrap();
    fs::set_permissions(&candidate, fs::Permissions::from_mode(0o644)).unwrap();
    let digest = fixture.review(&id);
    fs::set_permissions(&candidate, fs::Permissions::from_mode(0o400)).unwrap();
    assert_eq!(fixture.review(&id), digest);
    fixture.receipt(&["apply", &id, "--confirm", &digest], "applied");
    let root = fixture.project.path();
    assert_eq!(read(root, NEW_FILE), "new\n");
    assert_eq!(mode(&root.join(NEW_FILE)), 0o600);
    fixture.receipt(&["undo", &id, "--confirm", &digest], "undone");
    fixture.assert_unapplied();
}

#[test]
fn custom_git_excludes_cannot_hide_later_edits_from_undo_or_strand_apply() {
    for absolute in [false, true] {
        let fixture = Fixture::new();
        let root = fixture.project.path();
        let rules = root.join("global.ignore");
        fs::write(&rules, "large\n").unwrap();
        let config = if absolute {
            rules.to_str().unwrap()
        } else {
            "global.ignore"
        };
        git(root, &["config", "core.excludesFile", config]);
        git(root, &["add", "global.ignore"]);
        let large = root.join("large");
        let size = (1_u64 << 30) + 1;
        fs::File::create(&large).unwrap().set_len(size).unwrap();
        let (id, workspace) = fixture.start();
        fs::write(workspace.join("global.ignore"), "draft.txt\n").unwrap();
        fs::write(workspace.join("note.txt"), REVIEW_NOTE).unwrap();
        let digest = fixture.review(&id);
        fixture.receipt(&["apply", &id, "--confirm", &digest], "applied");
        fs::write(root.join("draft.txt"), "later\n").unwrap();
        fixture.rejected(&["undo", &id, "--confirm", &digest]);
        assert_eq!(read(root, "note.txt"), REVIEW_NOTE);
        assert_eq!(read(root, "global.ignore"), "draft.txt\n");
        fixture.receipt(&["show", &id], "applied");
        fs::write(root.join("draft.txt"), "user-draft\n").unwrap();
        fixture.receipt(&["undo", &id, "--confirm", &digest], "undone");
        assert_eq!(read(root, "global.ignore"), "large\n");
        assert_eq!(read(root, "note.txt"), USER_NOTE);
        assert_eq!(fs::metadata(large).unwrap().len(), size);
    }
}
