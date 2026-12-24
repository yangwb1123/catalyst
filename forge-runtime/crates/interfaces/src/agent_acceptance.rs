//! Explicit operator-side verification, outside the model loop and the Hub Run.
//! The Run outcome and historical events are never promoted to a gate verdict.
use std::{fmt, fs, io::Read, path::Path, process::ExitCode};

use forge_runtime_infrastructure::CapStdAgentWorkspace;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

use crate::{agent_candidate::fingerprint, run_command, runtime_domain::Cancellation};

#[cfg(unix)]
mod process;
mod verdict;

use verdict::Report;

#[derive(Debug)]
pub(crate) struct PreflightError(pub &'static str);

impl fmt::Display for PreflightError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "--accept requires a supported Git root and a regular harness/acceptance.mjs ({})",
            self.0
        )
    }
}

impl std::error::Error for PreflightError {}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum Status {
    Passed,
    Failed,
    Unknown,
    Stale,
    NotRun,
}

impl Status {
    pub(crate) fn exit_code(self) -> ExitCode {
        match self {
            Self::Passed => ExitCode::SUCCESS,
            Self::Failed => ExitCode::from(3),
            Self::Unknown | Self::Stale | Self::NotRun => ExitCode::from(4),
        }
    }
}

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct Receipt {
    pub status: Status,
    pub candidate_sha256: Option<String>,
}

pub(crate) struct Plan {
    workspace: CapStdAgentWorkspace,
    baseline: String,
    entry: [u8; 32],
}

impl Plan {
    pub(crate) fn prepare(workspace: &CapStdAgentWorkspace) -> Result<Self, PreflightError> {
        let root = workspace.canonical_path();
        let entry = entry_digest(root).map_err(PreflightError)?;
        let baseline = fingerprint(root).map_err(PreflightError)?;
        Ok(Self {
            workspace: workspace.clone(),
            baseline,
            entry,
        })
    }

    pub(crate) async fn finish(
        self,
        run_id: &str,
        skip: Option<&'static str>,
        json: bool,
    ) -> Receipt {
        let report = if let Some(reason) = skip {
            Report::unavailable(Status::NotRun, reason)
        } else {
            if !json {
                eprintln!(
                    "[acceptance] checking workspace with node harness/acceptance.mjs --json"
                );
            }
            self.verify().await
        };
        report.display(run_id, &self.baseline, json);
        Receipt {
            status: report.status,
            candidate_sha256: report.candidate_sha256,
        }
    }

    async fn verify(&self) -> Report {
        let cancel = Cancellation::default();
        let listener = run_command::cancellation_listener(cancel.clone());
        let workspace = self.workspace.clone();
        let entry = self.entry;
        let result = tokio::task::spawn_blocking(move || check(&workspace, entry, &cancel)).await;
        listener.abort();
        result.unwrap_or_else(|_| Report::unavailable(Status::Unknown, "verifier_interrupted"))
    }
}

#[cfg(unix)]
fn check(workspace: &CapStdAgentWorkspace, entry: [u8; 32], cancel: &Cancellation) -> Report {
    let root = workspace.canonical_path();
    let same_workspace = || {
        CapStdAgentWorkspace::open_selected(root).is_ok_and(|current| {
            current.workspace_identity() == workspace.workspace_identity()
                && current.canonical_path() == root
        })
    };
    if !same_workspace() {
        return Report::unavailable(Status::NotRun, "workspace_replaced");
    }
    let candidate = match fingerprint(root) {
        Ok(hash) => hash,
        Err(reason) => return Report::unavailable(Status::NotRun, reason),
    };
    if !same_workspace() || entry_digest(root) != Ok(entry) {
        return Report::unavailable(Status::NotRun, "acceptance_entry_changed");
    }
    let mut report = match process::run(root, cancel) {
        Ok((code, bytes)) => verdict::decode(code, &bytes),
        Err(reason) => Report::unavailable(Status::Unknown, reason),
    };
    match fingerprint(root) {
        Ok(after) if after != candidate || !same_workspace() || entry_digest(root) != Ok(entry) => {
            report.invalidate(Status::Stale, "candidate_changed");
        }
        Err(reason) => report.invalidate(Status::Unknown, reason),
        Ok(_) if cancel.is_cancelled() => report.invalidate(Status::Unknown, "cancelled"),
        Ok(_) => {}
    }
    report.candidate_sha256 = Some(candidate);
    report
}

#[cfg(not(unix))]
fn check(_: &CapStdAgentWorkspace, _: [u8; 32], _: &Cancellation) -> Report {
    Report::unavailable(Status::NotRun, "unsupported_platform")
}

// This detects a changed entry point. The whole project and its toolchain are
// trusted in --dev, including imported modules, tests and their descendants.
fn entry_digest(root: &Path) -> Result<[u8; 32], &'static str> {
    const INVALID: &str = "acceptance_entry_unavailable";
    const LIMIT: u64 = 2 * 1024 * 1024;
    let folder = root.join("harness");
    if !folder.symlink_metadata().is_ok_and(|m| m.is_dir()) {
        return Err(INVALID);
    }
    let path = folder.join("acceptance.mjs");
    if !path.symlink_metadata().is_ok_and(|m| m.is_file()) {
        return Err(INVALID);
    }
    let mut options = fs::File::options();
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK);
    }
    let file = options.read(true).open(path).map_err(|_| INVALID)?;
    let mut hash = Sha256::new();
    let count = std::io::copy(&mut file.take(LIMIT + 1), &mut hash).map_err(|_| INVALID)?;
    if count == 0 || count > LIMIT {
        return Err(INVALID);
    }
    Ok(hash.finalize().into())
}
