use std::{
    thread,
    time::{Duration, Instant},
};

use super::{
    Error, Request, Result, Runtime,
    cursor::Position,
    request::{Method, valid_id},
    tasks::Task,
};
use crate::runtime_domain::{
    OwnedRunCursor, OwnedRunStatus, OwnedRunSummary, OwnedRunTimelinePage,
};
use serde::Serialize;

pub(super) const MAX_JSON_INTEGER: u64 = (1 << 53) - 1;

#[derive(Serialize)]
pub(super) struct Session {
    id: String,
    title: String,
    created_at_ms: u64,
    updated_at_ms: u64,
}

#[derive(Serialize)]
#[serde(untagged)]
pub(super) enum Page {
    Sessions {
        sessions: Vec<Session>,
        has_more: bool,
        next_cursor: Option<String>,
    },
    Tasks {
        tasks: Vec<Task>,
        scanned: usize,
        has_more: bool,
        next_cursor: Option<String>,
    },
    Runs {
        conversation_id: String,
        runs: Vec<OwnedRunSummary>,
        has_more: bool,
        next_cursor: Option<String>,
    },
    Events {
        #[serde(flatten)]
        page: OwnedRunTimelinePage,
        status: OwnedRunStatus,
        latest_sequence: u64,
        next_cursor: String,
        timed_out: bool,
    },
}

impl Page {
    pub(super) fn continuation(&self) -> Option<&str> {
        match self {
            Self::Events {
                page,
                status,
                next_cursor,
                ..
            } if page.has_more || *status == OwnedRunStatus::Nonterminal => Some(next_cursor),
            _ => None,
        }
    }
}

impl Runtime {
    pub(super) fn read(&self, req: &Request) -> Result<Page> {
        match req.method {
            Method::Sessions => self.sessions(req),
            Method::Tasks => self.tasks(req),
            Method::Runs => self.runs(req),
            Method::Events => self.events(req),
        }
    }

    fn sessions(&self, req: &Request) -> Result<Page> {
        let key = self.scope.before(req)?;
        let before = key.as_ref().map(|(t, id)| (*t, id.as_str()));
        let (rows, has_more) = self.reader.sessions(before, req.limit())?;
        let mut sessions = Vec::with_capacity(rows.len());
        for row in rows {
            if !valid_id(&row.id)
                || row.updated_at_ms > MAX_JSON_INTEGER
                || row.created_at_ms > MAX_JSON_INTEGER
            {
                return Err(Error::InvalidState);
            }
            sessions.push(Session {
                id: row.id,
                title: row.title,
                created_at_ms: row.created_at_ms,
                updated_at_ms: row.updated_at_ms,
            });
        }
        let next_cursor = if has_more {
            let row = sessions.last().ok_or(Error::InvalidState)?;
            Some(
                self.scope
                    .encode(req, &Position::List(row.created_at_ms, row.id.clone()))?,
            )
        } else {
            None
        };
        Ok(Page::Sessions {
            sessions,
            has_more,
            next_cursor,
        })
    }

    fn runs(&self, req: &Request) -> Result<Page> {
        let before = self
            .scope
            .before(req)?
            .map(|(created_at_ms, run_id)| OwnedRunCursor {
                created_at_ms,
                run_id,
            });
        let page = self
            .reader
            .runs(req.session(), before.as_ref(), req.limit())?;
        if page.runs.iter().any(|run| {
            !valid_id(&run.run_id)
                || !valid_id(&run.prompt_id)
                || run.created_at_ms > MAX_JSON_INTEGER
                || run.latest_sequence > MAX_JSON_INTEGER
        }) || page.has_more != page.next_cursor.is_some()
        {
            return Err(Error::InvalidState);
        }
        let next_cursor = page
            .next_cursor
            .map(|c| {
                self.scope
                    .encode(req, &Position::List(c.created_at_ms, c.run_id))
            })
            .transpose()?;
        Ok(Page::Runs {
            conversation_id: page.conversation_id,
            runs: page.runs,
            has_more: page.has_more,
            next_cursor,
        })
    }

    fn events(&self, req: &Request) -> Result<Page> {
        let after = self.scope.after(req)?;
        let wait = Duration::from_millis(req.wait_ms());
        let started = Instant::now();
        let mut delay = Duration::from_millis(80);
        loop {
            let (page, summary) =
                self.reader
                    .events(req.session(), req.run(), after, req.limit())?;
            let remaining = wait.saturating_sub(started.elapsed());
            let idle = page.events.is_empty() && summary.status == OwnedRunStatus::Nonterminal;
            if !idle || remaining.is_zero() {
                return self.event_page(req, page, &summary, idle && !wait.is_zero());
            }
            // Each read releases the snapshot before waiting, so a writer
            // can commit new events even in rollback-journal mode.
            thread::sleep(delay.min(remaining));
            delay = (delay * 2).min(Duration::from_millis(400));
        }
    }

    fn event_page(
        &self,
        req: &Request,
        page: OwnedRunTimelinePage,
        summary: &OwnedRunSummary,
        timed_out: bool,
    ) -> Result<Page> {
        let through = page.scanned_through_sequence;
        if page
            .events
            .iter()
            .any(|e| e.emitted_at_ms > MAX_JSON_INTEGER)
            || summary.latest_sequence > MAX_JSON_INTEGER
            || through > summary.latest_sequence
            || page.has_more != (through < summary.latest_sequence)
            || (page.has_more && page.events.is_empty())
        {
            return Err(Error::InvalidState);
        }
        let next_cursor = self.scope.encode(req, &Position::Sequence(through))?;
        Ok(Page::Events {
            page,
            status: summary.status,
            latest_sequence: summary.latest_sequence,
            next_cursor,
            timed_out,
        })
    }
}
