//! Local, explicitly enabled commands. Only the worker owns execution,
//! including admission and durable setup. Dropping a client never owns it.
mod admission;
mod cancellation;
mod input;
mod process;

use super::{Control, Error, Result, RunExecutionGuard, Service, SqliteHubStore, wire};
use crate::{
    runtime_application::HubService,
    runtime_domain::{HubStoreError, OwnedRunStatus, Project, RunInspection, RunStoreError},
};
use input::{Action, Input, Target};
pub(super) use process::worker;
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use std::{
    io::{self, Write},
    path::Path,
    sync::Arc,
};

#[derive(Clone, Copy)]
enum Open {
    Create,
    Execute,
}

struct Context<'a> {
    db: &'a Path,
    store: Arc<SqliteHubStore>,
    project: Project,
}

impl Service {
    fn paths(&self) -> Result<(&Path, &Path)> {
        let (db, root) = self.target.as_ref().map_err(|e| *e)?;
        if root.canonicalize().as_ref().ok() != Some(root) {
            return Err(Error::Unavailable);
        }
        Ok((db, root))
    }

    pub(super) fn request_cancel(&mut self, session: &str, run: &str) -> Result<String> {
        let reader = &self.connect()?.reader;
        let (summary, _) = reader.control_result(session, run)?;
        if summary.status != OwnedRunStatus::Nonterminal {
            return Err(Error::Conflict);
        }
        let project = reader.project_id().to_owned();
        cancellation::request(self.paths()?.0, run)?;
        Ok(project)
    }

    fn context(&self, mode: Open) -> Result<Context<'_>> {
        let (db, root) = self.paths()?;
        let store = Arc::new(match mode {
            Open::Create => SqliteHubStore::open(db)?,
            Open::Execute => SqliteHubStore::open_local_worker(db)?,
        });
        let hub = HubService::new(store.clone());
        let project = if matches!(mode, Open::Create) {
            hub.open_project(root).map_err(|_| Error::Unavailable)?
        } else {
            hub.project_by_path(root)
                .map_err(|_| Error::Unavailable)?
                .ok_or(Error::NotFound)?
        };
        Ok(Context { db, store, project })
    }
}

fn digest(project_id: &str, key: &str) -> String {
    let mut hash = Sha256::new();
    hash.update(b"forgeos.runtime.control/v1");
    for input in [project_id, key] {
        hash.update((input.len() as u64).to_be_bytes());
        hash.update(input.as_bytes());
    }
    format!("{:x}", hash.finalize())
}

impl Context<'_> {
    fn create(&self, key: &str, title: &str) -> Result<Value> {
        let key = format!("runtime-session-{}", digest(&self.project.id, key));
        let session = self
            .store
            .create_local_session(&self.project, title, &key)
            .map_err(|err| match err {
                HubStoreError::Conflict { .. } => Error::Conflict,
                other => Error::from(other),
            })?;
        Ok(json!({"conversation_id":session.id}))
    }

    fn lookup(&self, target: &Target<'_>) -> Result<RunInspection> {
        let reader = super::LocalRuntimeReader::open(self.db, &self.project.path)?;
        if reader.project_id() != self.project.id {
            return Err(Error::NotFound);
        }
        Ok(reader.inspect_control_run(target.session, target.run)?)
    }
}

fn response(project: &str, input: &Input, data: &Value) -> Result<Vec<u8>> {
    let value = json!({"v":1,"id":input.id,"ok":true,"method":input.method,
            "project_id":project,"data":data});
    let bytes = serde_json::to_vec(&value).map_err(|_| Error::InvalidState)?;
    if bytes.len() + 1 > wire::OUTPUT_LIMIT {
        return Err(Error::ResultTooLarge);
    }
    Ok(bytes)
}

impl From<RunStoreError> for Error {
    fn from(err: RunStoreError) -> Self {
        match err {
            RunStoreError::NotFound { .. } => Self::NotFound,
            RunStoreError::Conflict { .. } => Self::Conflict,
            RunStoreError::Corrupt { .. } => Self::InvalidState,
            RunStoreError::Unavailable { .. } => Self::Unavailable,
        }
    }
}

fn dispatch(
    service: &mut Service,
    config: &Control,
    input: &Input,
    line: &[u8],
) -> Result<Vec<u8>> {
    let action = input.action(config)?;
    match action {
        Action::Submit(_) | Action::Resume(..) => process::launch(service, config, line),
        Action::Create(key, title) => {
            let context = service.context(Open::Create)?;
            response(&context.project.id, input, &context.create(key, title)?)
        }
        Action::Result(target) => {
            let reader = &service.connect()?.reader;
            let (summary, answer) = reader.control_result(target.session, target.run)?;
            let mut data = json!({"conversation_id":target.session,"run_id":target.run,
                "latest_sequence":summary.latest_sequence,"status":summary.status});
            if let Some(answer) = answer {
                data["answer"] = Value::String(answer);
            }
            response(reader.project_id(), input, &data)
        }
        Action::Cancel(target) => {
            let project = service.request_cancel(target.session, target.run)?;
            response(
                &project,
                input,
                &json!({"conversation_id":target.session,
                "run_id":target.run,"cancel_requested":true}),
            )
        }
    }
}

pub(super) fn handle(
    service: &mut Service,
    config: &Control,
    line: &[u8],
    out: &mut impl Write,
) -> io::Result<bool> {
    let input = match Input::parse(line) {
        Ok(value) => value,
        Err(error) => return wire::failure(out, None, error),
    };
    match dispatch(service, config, &input, line) {
        Ok(bytes) => {
            // A child can reject a submission. The one-shot CLI reflects
            // this in its exit code, while a server keeps reading frames.
            let ok = serde_json::from_slice::<Value>(&bytes).is_ok_and(|value| value["ok"] == true);
            wire::emit(out, &bytes).map(|()| ok)
        }
        Err(error) => wire::failure(out, Some(&input.id), error),
    }
}
