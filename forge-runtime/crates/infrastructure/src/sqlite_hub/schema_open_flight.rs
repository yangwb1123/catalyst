//! Coordinates overlapping opens, never persistent state or schema authority.

use std::{
    collections::{HashMap, hash_map::Entry},
    path::PathBuf,
    sync::{Arc, LazyLock, Mutex, OnceLock, PoisonError},
};

use super::HubStoreError;

static ACTIVE: LazyLock<Mutex<HashMap<PathBuf, Arc<Completion>>>> =
    LazyLock::new(|| Mutex::new(HashMap::new()));

type Completion = OnceLock<Result<(), HubStoreError>>;

pub(super) enum Admission {
    Leader(Leader),
    Follower(Follower),
}

pub(super) struct Leader {
    key: PathBuf,
    completion: Arc<Completion>,
}

pub(super) struct Follower(Arc<Completion>);

pub(super) fn admit(key: PathBuf) -> Admission {
    let mut active = ACTIVE.lock().unwrap_or_else(PoisonError::into_inner);
    match active.entry(key) {
        Entry::Occupied(entry) => Admission::Follower(Follower(Arc::clone(entry.get()))),
        Entry::Vacant(entry) => {
            let key = entry.key().clone();
            let completion = Arc::clone(entry.insert(Arc::new(Completion::new())));
            Admission::Leader(Leader { key, completion })
        }
    }
}

impl Leader {
    pub(super) fn finish(self, result: Result<(), HubStoreError>) {
        let _ = self.completion.set(result);
    }
}

impl Drop for Leader {
    fn drop(&mut self) {
        // Publish before removing the key so existing waiters always see a
        // completion, even if the initializing thread unwinds.
        let mut active = ACTIVE.lock().unwrap_or_else(PoisonError::into_inner);
        if self.completion.get().is_none() {
            let _ = self.completion.set(Err(HubStoreError::Unavailable {
                message: "overlapping Hub open did not complete".into(),
            }));
        }
        active.remove(&self.key);
    }
}

impl Follower {
    pub(super) fn wait(self) -> Result<(), HubStoreError> {
        self.0.wait().clone()
    }
}

#[cfg(test)]
#[path = "tests/schema_open_flight.rs"]
mod tests;
