//! Project-scoped local metadata, shared by one-shot clients and a long-lived
//! parent process. The authenticated Coordinator uses a separate RPC bridge.
#[cfg(unix)]
mod approvals;
mod control;
mod cursor;
mod pages;
mod request;
mod task_cli;
mod tasks;
mod wire;

use crate::{
    args::Args,
    runtime_domain::HubStoreError,
    state_path::{canonical_project, hub_database_path},
};
#[cfg(unix)]
use forge_runtime_infrastructure::CapStdAgentWorkspace;
pub(crate) use forge_runtime_infrastructure::LocalRuntimeReader;
use forge_runtime_infrastructure::{RunExecutionGuard, SqliteHubStore};
use request::Request;
pub(crate) use request::{is_method, parse};
use serde::Serialize;
use std::{
    io,
    path::{Path, PathBuf},
    process::ExitCode,
};
use task_cli::TaskCommand;
#[cfg(unix)]
pub(crate) use tasks::{Task, cancel_task, task_answer, task_page};

#[cfg(unix)]
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub(crate) enum ApprovalMode {
    Patches,
    Commands,
}

#[derive(Debug, Eq, PartialEq)]
pub(crate) enum Command {
    Serve(Option<Control>),
    #[cfg(unix)]
    Approvals(ApprovalMode),
    Worker(Control),
    Task(TaskCommand),
    Read {
        request: Request,
        follow: bool,
    },
}

#[derive(Debug, Eq, PartialEq)]
pub(crate) struct Control {
    model: Option<String>,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
enum Error {
    InvalidRequest,
    InvalidCursor,
    RequestTooLarge,
    InvalidState,
    Unavailable,
    NotFound,
    Busy,
    Conflict,
    ResultTooLarge,
}

impl From<HubStoreError> for Error {
    fn from(value: HubStoreError) -> Self {
        match value {
            HubStoreError::NotFound { .. } => Self::NotFound,
            HubStoreError::Conflict { .. } => Self::InvalidCursor,
            HubStoreError::Corrupt { .. } => Self::InvalidState,
            HubStoreError::Unavailable { .. } => Self::Unavailable,
        }
    }
}

type Result<T> = std::result::Result<T, Error>;

struct Runtime {
    reader: LocalRuntimeReader,
    scope: cursor::Scope,
}

// Resolve the project once, even if a client sends requests before the Hub
// exists. Only cache a successful open, so a busy first read can be retried.
struct Service {
    target: Result<(PathBuf, PathBuf)>,
    runtime: Option<Runtime>,
}

pub(crate) fn is_task_id(run_id: &str) -> bool {
    LocalRuntimeReader::is_control_run_id(run_id)
}

impl Service {
    fn new(args: &Args) -> Self {
        Self {
            target: Self::target(args),
            runtime: None,
        }
    }

    fn target(args: &Args) -> Result<(PathBuf, PathBuf)> {
        let project = args.project.as_deref().ok_or(Error::InvalidRequest)?;
        let root = canonical_project(project).map_err(|_| Error::Unavailable)?;
        let database =
            hub_database_path(args.state_dir.as_deref()).map_err(|_| Error::Unavailable)?;
        Ok((database, root))
    }

    fn connect(&mut self) -> Result<&Runtime> {
        if self.runtime.is_none() {
            let (database, root) = self.target.as_ref().map_err(|e| *e)?;
            self.runtime = Some(Runtime::open(database, root)?);
        }
        self.runtime.as_ref().ok_or(Error::Unavailable)
    }
}

impl Runtime {
    fn open(database: &Path, root: &Path) -> Result<Self> {
        let reader = LocalRuntimeReader::open(database, root)?;
        let path = database.canonicalize().map_err(|_| Error::Unavailable)?;
        let id = reader.project_id();
        if !request::valid_id(id) {
            return Err(Error::InvalidState);
        }
        let scope = cursor::Scope::new(&path, root, id);
        Ok(Self { reader, scope })
    }
}

pub(crate) async fn run(args: &Args, command: &Command) -> ExitCode {
    let mut service = Service::new(args);
    if let Command::Worker(config) = command {
        return control::worker(&service, config, args.project.as_deref()).await;
    }
    let mut out = io::stdout().lock();
    let result = match command {
        #[cfg(unix)]
        Command::Approvals(mode) => approvals::serve(args, *mode, io::stdin().lock(), &mut out),
        Command::Serve(config) => {
            wire::serve(&mut service, config.as_ref(), io::stdin().lock(), &mut out)
        }
        Command::Worker(_) => unreachable!(),
        Command::Task(task) => task.execute(&mut service, &mut out),
        Command::Read { request, follow } => wire::read(&mut service, request, *follow, &mut out),
    };
    match result {
        Ok(true) => ExitCode::SUCCESS,
        Ok(false) => ExitCode::FAILURE,
        Err(_) => {
            eprintln!("Local runtime transport closed");
            ExitCode::FAILURE
        }
    }
}

/// The TUI can reopen history while an observer shares a live WAL with a writer.
/// The ordinary CLI continues to require an immutable, idle Hub.
#[cfg(unix)]
pub(crate) fn run_history(
    args: &Args,
) -> std::result::Result<crate::runtime_application::RunService, Box<dyn std::error::Error>> {
    let database = hub_database_path(args.state_dir.as_deref())?;
    let store = SqliteHubStore::open_existing_current_read_only(&database)
        .or_else(|_| SqliteHubStore::open_existing_current_live_read_only(&database))?;
    Ok(crate::runtime_application::RunService::new(
        std::sync::Arc::new(store),
    ))
}
