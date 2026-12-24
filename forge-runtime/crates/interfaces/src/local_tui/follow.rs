//! Read-only observation of a Run owned by another process. The worker has
//! neither a child handle nor a cancellation token for the observed Run.
use super::{App, Journal, Page, Result};
use crate::{
    local_runtime::LocalRuntimeReader,
    runtime_domain::{
        HubStoreError, OwnedRunStatus, OwnedRunTimelineEvent, OwnedRunTimelineEventType,
        OwnedRunTimelinePage,
    },
    state_path::{canonical_project, hub_database_path},
};
use std::{
    path::PathBuf,
    sync::mpsc::{self, Receiver, RecvTimeoutError, SyncSender, TryRecvError},
    thread,
    time::Duration,
};

const PAGE: usize = 32;
const INTERVAL: Duration = Duration::from_millis(500);
const UNAVAILABLE: &str = "Follow unavailable · check the local project and Run";

struct Target {
    database: PathBuf,
    project: PathBuf,
    session: String,
    run: String,
    latest: u64,
}

struct Update {
    events: Vec<OwnedRunTimelineEvent>,
    status: String,
    finished: bool,
}

pub(super) struct Follow {
    updates: Option<Receiver<Result<Update>>>,
    observed: bool,
    // Dropping the view wakes a waiting reader and releases a blocked sender.
    // An in-flight SQLite read can finish without holding up terminal exit.
    _watching: mpsc::Sender<()>,
}

impl App<'_> {
    pub(super) fn start_follow(&mut self) -> Result<()> {
        let run = self
            .history
            .runs
            .get(self.history.run)
            .ok_or("Select a local Run to follow")?;
        let session = self.history.selected().ok_or(UNAVAILABLE)?;
        if session.id != run.conversation_id || self.journal.title != run.run_id {
            return Err("Refresh the selected Run before following");
        }
        self.follow_run(
            session.id.clone(),
            run.run_id.clone(),
            self.journal.latest_sequence,
        )
    }

    pub(super) fn follow_run(&mut self, session: String, run: String, latest: u64) -> Result<()> {
        let target = Target {
            database: hub_database_path(self.args.state_dir.as_deref()).map_err(|_| UNAVAILABLE)?,
            project: self.args.project.clone().ok_or(UNAVAILABLE)?,
            session,
            run: run.clone(),
            latest,
        };
        self.following = Some(target.start()?);
        self.journal = Journal {
            title: run,
            ..Journal::default()
        };
        self.scroll = usize::MAX;
        self.status = "Opening local Run metadata…".into();
        Ok(())
    }

    pub(super) fn close_follow(&mut self) -> Result<()> {
        let observed = self.following.take().is_some_and(|view| view.observed);
        if self.page == Page::Tasks {
            return self.refresh_tasks();
        }
        if !observed {
            // A failed observation can mean the session is now account-owned.
            // Returning to the keyboard must not fetch the private journal.
            self.journal = Journal::default();
            self.journal.trace.push("Run", "Local history closed");
            self.status = "Follow closed · Enter to open local history".into();
            return Ok(());
        }
        // Refresh recovery eligibility once, after leaving the pinned view.
        self.load()?;
        self.status = "Back to local Run history".into();
        Ok(())
    }

    pub(super) fn poll_follow(&mut self) -> bool {
        let Some(follow) = &mut self.following else {
            return false;
        };
        let Some(updates) = &follow.updates else {
            return false;
        };
        let update = match updates.try_recv() {
            Ok(update) => update,
            Err(TryRecvError::Empty) => return false,
            Err(TryRecvError::Disconnected) => Err("Follow reader stopped · reopen to retry"),
        };
        match update {
            Err(message) => {
                follow.updates = None;
                follow.observed = false;
                if self.page == Page::Tasks {
                    self.board = super::board::Board::default();
                }
                self.journal = Journal::default();
                self.message(message);
            }
            Ok(update) => {
                follow.observed = true;
                if update.finished {
                    follow.updates = None;
                }
                self.status = update.status;
                for event in update.events {
                    self.journal.trace.push("Event", &marker(&event));
                }
            }
        }
        true
    }
}

impl Target {
    fn start(self) -> Result<Follow> {
        let (tx, updates) = mpsc::sync_channel(1);
        let (watching, stop) = mpsc::channel();
        thread::Builder::new()
            .name("forge-follow".into())
            .spawn(move || {
                if let Err(message) = self.observe(&tx, &stop) {
                    let _ = tx.send(Err(message));
                }
            })
            .map_err(|_| "Could not start the local Run reader")?;
        Ok(Follow {
            updates: Some(updates),
            observed: false,
            _watching: watching,
        })
    }

    fn observe(&self, tx: &SyncSender<Result<Update>>, stop: &Receiver<()>) -> Result<()> {
        let project = canonical_project(&self.project).map_err(|_| UNAVAILABLE)?;
        let reader = LocalRuntimeReader::open(&self.database, &project).map_err(|_| UNAVAILABLE)?;
        // Seed a short tail from the already displayed journal, then only
        // request markers beyond the last validated page.
        let mut after = self.latest.saturating_sub(10);
        let mut head = self.latest;
        let mut initial = true;
        loop {
            let (page, summary) = reader
                .events(&self.session, &self.run, after, PAGE)
                .map_err(|error| match error {
                    HubStoreError::Unavailable { .. } => "Hub unavailable · reopen follow to retry",
                    HubStoreError::NotFound { .. } => "Select a local Run in this project",
                    HubStoreError::Conflict { .. } => "Refresh Run history before following",
                    HubStoreError::Corrupt { .. } => "Invalid Hub state · follow stopped",
                })?;
            check_progress(&page, head, summary.latest_sequence)?;
            after = page.scanned_through_sequence;
            head = summary.latest_sequence;
            let finished = !page.has_more && summary.status != OwnedRunStatus::Nonterminal;
            if initial || !page.events.is_empty() || finished {
                let update = Update {
                    events: page.events,
                    status: progress(summary.status, after, head),
                    finished,
                };
                if tx.send(Ok(update)).is_err() || finished {
                    return Ok(());
                }
                initial = false;
            }
            let wait = if page.has_more {
                Duration::ZERO
            } else {
                INTERVAL
            };
            if stop.recv_timeout(wait) != Err(RecvTimeoutError::Timeout) {
                return Ok(());
            }
        }
    }
}

fn check_progress(page: &OwnedRunTimelinePage, previous: u64, head: u64) -> Result<()> {
    if head < previous
        || page.scanned_through_sequence > head
        || page.has_more != (page.scanned_through_sequence < head)
        || (page.has_more && page.events.is_empty())
    {
        return Err("Run history changed · refresh before following");
    }
    Ok(())
}

fn progress(status: OwnedRunStatus, after: u64, head: u64) -> String {
    if after < head {
        return format!("Following · seq {after} of {head}");
    }
    let outcome = match status {
        OwnedRunStatus::Nonterminal => {
            return format!("Following · seq {after} · waiting for events");
        }
        OwnedRunStatus::Completed => "Completed",
        OwnedRunStatus::Cancelled => "Cancelled",
        OwnedRunStatus::Failed => "Failed",
        OwnedRunStatus::LimitExceeded => "Limit exceeded",
    };
    format!("{outcome} · seq {after} · follow ended")
}

fn marker(event: &OwnedRunTimelineEvent) -> String {
    let kind = match event.event_type {
        OwnedRunTimelineEventType::RunStarted => "Run started",
        OwnedRunTimelineEventType::TurnStarted => "Turn started",
        OwnedRunTimelineEventType::Activity => "Activity",
        OwnedRunTimelineEventType::RunFinished => "Run finished",
    };
    let time = event.emitted_at_ms / 1000;
    format!(
        "#{}  {:02}:{:02}:{:02}Z  {kind}",
        event.seq,
        time / 3600 % 24,
        time / 60 % 60,
        time % 60
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn terminal_summary_does_not_finish_a_partial_page() {
        let page = OwnedRunTimelinePage {
            conversation_id: "session".into(),
            run_id: "run".into(),
            after_sequence: 5,
            scanned_through_sequence: 6,
            has_more: true,
            events: vec![OwnedRunTimelineEvent {
                seq: 6,
                emitted_at_ms: 3_723_000,
                event_type: OwnedRunTimelineEventType::Activity,
            }],
        };
        assert!(check_progress(&page, 6, 7).is_ok());
        assert_eq!(marker(&page.events[0]), "#6  01:02:03Z  Activity");
        assert_eq!(
            progress(OwnedRunStatus::Completed, 6, 7),
            "Following · seq 6 of 7"
        );
        assert!(check_progress(&page, 8, 7).is_err());
        assert!(check_progress(&page, 6, 6).is_err());
        assert!(check_progress(&page, 5, 5).is_err());
    }

    #[test]
    fn all_terminal_statuses_are_visible_when_the_cursor_catches_up() {
        for (status, label) in [
            (OwnedRunStatus::Completed, "Completed"),
            (OwnedRunStatus::Cancelled, "Cancelled"),
            (OwnedRunStatus::Failed, "Failed"),
            (OwnedRunStatus::LimitExceeded, "Limit exceeded"),
        ] {
            assert_eq!(
                progress(status, 7, 7),
                format!("{label} · seq 7 · follow ended")
            );
        }
    }
}
