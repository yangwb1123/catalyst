//! Local-only Git operations for an isolated review workspace. Only the new
//! workspace owns a repository. Diff and apply operate on raw worktree bytes.
use std::{fs, io::ErrorKind, path::Path, process::Command};

mod paths;
mod process;
#[cfg(test)]
mod tests;

const FAILED: &str = "changes_git_failed";
const LIMIT: &str = "changes_patch_too_large";
const MAX_PATCH: usize = 8 * 1024 * 1024;

fn git(root: &Path) -> Command {
    configure(root, Command::new("git"))
}

fn configure(root: &Path, mut git: Command) -> Command {
    git.current_dir(root).env_clear();
    if let Some(path) = std::env::var_os("PATH") {
        git.env("PATH", path);
    }
    git.env("LC_ALL", "C")
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_CONFIG_GLOBAL", "/dev/null")
        .env("GIT_ATTR_NOSYSTEM", "1")
        .env("GIT_ALLOW_PROTOCOL", "")
        .env("GIT_TERMINAL_PROMPT", "0")
        .env("GIT_OPTIONAL_LOCKS", "0")
        .arg("--no-pager")
        .args([
            "-c",
            "core.fsmonitor=false",
            "-c",
            "core.hooksPath=/dev/null",
        ])
        .args(["-c", "core.autocrlf=false", "-c", "gc.auto=0"])
        .args(["-c", "maintenance.auto=false"]);
    git
}

pub(super) fn initialize(work: &Path) -> Result<(), &'static str> {
    if !work.symlink_metadata().is_ok_and(|m| m.is_dir())
        || !work
            .join(".git")
            .symlink_metadata()
            .is_err_and(|e| e.kind() == ErrorKind::NotFound)
    {
        return Err("changes_git_not_fresh");
    }
    let local = |args: &[&str]| {
        let mut command = git(work);
        command.args(["--git-dir=.git", "--work-tree=."]).args(args);
        process::silent(command, &[])
    };
    local(&["init", "--quiet", "--template=", "--initial-branch=main"])?;
    // Even a nested .gitattributes must not normalize CRLF, expand $Id$ or
    // transcode the baseline. This override stays in the private repository.
    let info = work.join(".git/info");
    fs::create_dir_all(&info).map_err(|_| FAILED)?;
    fs::write(
        info.join("attributes"),
        b"* -text -eol -ident -filter -working-tree-encoding\n",
    )
    .map_err(|_| FAILED)?;
    local(&["add", "-f", "--all", "--", "."])?;
    local(&[
        "-c",
        "user.name=Forge",
        "-c",
        "user.email=forge@localhost",
        "commit",
        "--quiet",
        "--allow-empty",
        "--no-gpg-sign",
        "--no-verify",
        "-m",
        "Review baseline",
    ])
}

// Suppress repository discovery, including any enclosing repository. The
// original index, local config (including filter commands) and attributes
// must never participate in comparing or applying the two byte snapshots.
fn standalone(root: &Path) -> Command {
    let mut command = git(root);
    command.arg("--git-dir=/dev/null");
    command
}

pub(super) fn patch(parent: &Path) -> Result<Vec<u8>, &'static str> {
    let mut command = standalone(parent);
    command.args([
        "diff",
        "--no-index",
        "--binary",
        "--full-index",
        "--no-renames",
        "--no-ext-diff",
        "--no-textconv",
        "--no-color",
        "--",
        "before",
        "after",
    ]);
    let (code, bytes) = process::run(command, &[])?;
    match (code, bytes.is_empty()) {
        (0, true) | (1, false) => Ok(bytes),
        _ => Err(FAILED),
    }
}

pub(super) fn apply(root: &Path, patch: &[u8], reverse: bool) -> Result<(), &'static str> {
    if patch.is_empty() {
        return Ok(());
    }
    if patch.len() > MAX_PATCH {
        return Err(LIMIT);
    }
    let command = |options: &[&str]| {
        // Git may replace a private file by creating a new one. Restrict
        // creation in the child only, even if post-apply verification fails.
        // The script is constant. No patch data or paths enter shell syntax.
        let mut child = Command::new("/bin/sh");
        child.args(["-c", r#"umask 077 && exec git "$@""#, "forge-git"]);
        let mut git = configure(root, child);
        git.arg("--git-dir=/dev/null");
        git.args([
            "apply",
            "-p2",
            "--whitespace=nowarn",
            "--no-ignore-whitespace",
        ]);
        if reverse {
            git.arg("--reverse");
        }
        git.args(options).arg("-");
        git
    };
    // Use Git's own path decoding before --check can open a named pipe or
    // walk through a symlink. Only accept ordinary file diffs from patch().
    let (code, paths) = process::run(command(&["--numstat", "-z"]), patch)?;
    if code != 0 || paths.is_empty() {
        return Err(FAILED);
    }
    paths::validate(root, patch, &paths)?;
    process::silent(command(&["--check"]), patch)?;
    process::silent(command(&[]), patch)
}
