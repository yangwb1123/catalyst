use crate::runtime_domain::{MAX_HUB_ENTITY_ID_BYTES, OwnedRunStatus};
use serde::{Deserialize, Deserializer, Serialize};
use std::collections::VecDeque;

use super::{Command, Error, Result};

const USAGE: &str =
    "expected runtime serve, sessions, tasks, runs, events, submit, result, cancel or resume";
const INVALID: &str =
    "invalid runtime arguments. Check the method, identifiers, cursor, limit and wait.";
pub(super) const MAX_WAIT_MS: u64 = 5_000;
const DEFAULT_LIMIT: usize = 20;
const MAX_CURSOR: usize = 512;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub(super) enum Method {
    Sessions,
    Tasks,
    Runs,
    Events,
}

impl<'de> Deserialize<'de> for Method {
    fn deserialize<D: Deserializer<'de>>(input: D) -> std::result::Result<Self, D::Error> {
        Self::try_from(String::deserialize(input)?).map_err(serde::de::Error::custom)
    }
}

impl TryFrom<String> for Method {
    type Error = &'static str;

    fn try_from(name: String) -> std::result::Result<Self, Self::Error> {
        match name.as_str() {
            "sessions" => Ok(Self::Sessions),
            "tasks" => Ok(Self::Tasks),
            "runs" => Ok(Self::Runs),
            "events" => Ok(Self::Events),
            _ => Err(USAGE),
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct Request {
    v: u8,
    pub(super) id: String,
    pub(super) method: Method,
    #[serde(default)]
    conversation_id: Field<String>,
    #[serde(default)]
    run_id: Field<String>,
    #[serde(default)]
    cursor: Field<String>,
    #[serde(default)]
    limit: Field<usize>,
    #[serde(default)]
    wait_ms: Field<u64>,
    #[serde(default)]
    status: Field<String>,
}

// Only absent fields default to None. Present fields must decode as T, so
// explicit nulls and values of the wrong type never select a default.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub(super) struct Field<T>(pub(super) Option<T>);

impl<'de, T: Deserialize<'de>> Deserialize<'de> for Field<T> {
    fn deserialize<D: Deserializer<'de>>(input: D) -> std::result::Result<Self, D::Error> {
        T::deserialize(input).map(|value| Self(Some(value)))
    }
}

pub(super) fn valid_id(value: &str) -> bool {
    !value.is_empty()
        && value.len() <= MAX_HUB_ENTITY_ID_BYTES
        && !value.chars().any(|c| c.is_control() || c.is_whitespace())
}

pub(super) fn valid_request_id(id: &str) -> bool {
    (1..=64).contains(&id.len())
        && id
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b"-._".contains(&b))
}

impl Request {
    pub(super) fn cursor(&self) -> Option<&str> {
        self.cursor.0.as_deref()
    }

    pub(super) fn advance(&mut self, cursor: &str) {
        self.cursor.0 = Some(cursor.to_owned());
    }

    pub(super) fn validate(&self) -> Result<()> {
        let events = self.method == Method::Events;
        if self.v != 1
            || !self.valid_request_id()
            || self.conversation_id.0.is_some()
                != matches!(self.method, Method::Events | Method::Runs)
            || self.status().is_err()
            || self.run_id.0.is_some() != events
            || (!events && self.wait_ms.0.is_some())
            || !self.conversation_id.0.as_deref().is_none_or(valid_id)
            || !self.run_id.0.as_deref().is_none_or(valid_id)
            || !(1..=32).contains(&self.limit())
            || self.wait_ms() > MAX_WAIT_MS
        {
            return Err(Error::InvalidRequest);
        }
        if self
            .cursor
            .0
            .as_ref()
            .is_some_and(|c| c.is_empty() || c.len() > MAX_CURSOR)
        {
            return Err(Error::InvalidCursor);
        }
        Ok(())
    }

    pub(super) fn valid_request_id(&self) -> bool {
        valid_request_id(&self.id)
    }

    pub(super) fn limit(&self) -> usize {
        self.limit.0.unwrap_or(DEFAULT_LIMIT)
    }

    pub(super) fn wait_ms(&self) -> u64 {
        self.wait_ms.0.unwrap_or(0)
    }

    // Decode from a string only. A map such as {"completed":null} is
    // another Serde representation of a unit variant, invalid on this wire.
    pub(super) fn status(&self) -> Result<Option<OwnedRunStatus>> {
        let Some(value) = self.status.0.as_deref() else {
            return Ok(None);
        };
        if self.method != Method::Tasks {
            return Err(Error::InvalidRequest);
        }
        match value {
            "nonterminal" => Ok(Some(OwnedRunStatus::Nonterminal)),
            "completed" => Ok(Some(OwnedRunStatus::Completed)),
            "cancelled" => Ok(Some(OwnedRunStatus::Cancelled)),
            "failed" => Ok(Some(OwnedRunStatus::Failed)),
            "limit_exceeded" => Ok(Some(OwnedRunStatus::LimitExceeded)),
            _ => Err(Error::InvalidRequest),
        }
    }

    pub(super) fn session(&self) -> &str {
        self.conversation_id.0.as_deref().unwrap_or_default()
    }

    pub(super) fn run(&self) -> &str {
        self.run_id.0.as_deref().unwrap_or_default()
    }
}

fn number(tokens: &mut VecDeque<String>) -> std::result::Result<u64, String> {
    tokens
        .pop_front()
        .filter(|s| s.bytes().all(|b| b.is_ascii_digit()))
        .and_then(|s| s.parse().ok())
        .ok_or_else(|| INVALID.to_owned())
}

// A misplaced legacy demo switch must not turn command arguments into a
// prompt that can be echoed to stdout alongside a file's contents.
pub(crate) fn is_method(name: Option<&str>) -> bool {
    matches!(
        name,
        Some(
            "tasks"
                | "submit"
                | "cancel"
                | "resume"
                | "result"
                | "serve"
                | "worker"
                | "events"
                | "runs"
                | "sessions"
        )
    )
}

pub(crate) fn parse(tokens: &mut VecDeque<String>) -> std::result::Result<Command, String> {
    let name = tokens.pop_front().ok_or(USAGE)?;
    if matches!(name.as_str(), "serve" | "worker") {
        return server(&name, tokens);
    }
    if matches!(name.as_str(), "submit" | "result" | "cancel" | "resume") {
        return super::TaskCommand::parse(&name, tokens).map(Command::Task);
    }
    let method = Method::try_from(name)?;
    let request = Request {
        v: 1,
        id: "cli".into(),
        method,
        conversation_id: Field(
            matches!(method, Method::Events | Method::Runs)
                .then(|| tokens.pop_front())
                .flatten(),
        ),
        run_id: Field(
            (method == Method::Events)
                .then(|| tokens.pop_front())
                .flatten(),
        ),
        cursor: Field(None),
        limit: Field(None),
        wait_ms: Field(None),
        status: Field(None),
    };
    if request.session().starts_with('-') || request.run().starts_with('-') {
        return Err(INVALID.into());
    }
    parse_options(request, tokens)
}

fn parse_options(
    mut request: Request,
    tokens: &mut VecDeque<String>,
) -> std::result::Result<Command, String> {
    let mut follow = false;
    while let Some(key) = tokens.pop_front() {
        match key.as_str() {
            "--cursor" if request.cursor.0.is_none() => {
                request.cursor.0 = Some(tokens.pop_front().ok_or(INVALID)?);
            }
            "--limit" if request.limit.0.is_none() => {
                request.limit.0 = Some(usize::try_from(number(tokens)?).map_err(|_| INVALID)?);
            }
            "--status" if request.status.0.is_none() => {
                request.status.0 = Some(tokens.pop_front().ok_or(INVALID)?);
            }
            "--wait-ms" if request.wait_ms.0.is_none() => request.wait_ms.0 = Some(number(tokens)?),
            "--follow" if !follow && request.method == Method::Events => follow = true,
            _ => return Err(INVALID.into()),
        }
    }
    if follow && request.wait_ms.0 == Some(0) {
        return Err(INVALID.into());
    }
    if follow {
        request.wait_ms.0.get_or_insert(2_000);
    }
    request.validate().map_err(|_| INVALID.to_owned())?;
    Ok(Command::Read { request, follow })
}

fn server(name: &str, tokens: &mut VecDeque<String>) -> std::result::Result<Command, String> {
    if name == "serve" && tokens.is_empty() {
        return Ok(Command::Serve(None));
    }
    #[cfg(unix)]
    if name == "serve" && tokens.len() == 1 {
        let mode = match tokens.front().map(String::as_str) {
            Some("--approvals") => Some(super::ApprovalMode::Patches),
            Some("--commands") => Some(super::ApprovalMode::Commands),
            _ => None,
        };
        if let Some(mode) = mode {
            tokens.pop_front();
            return Ok(Command::Approvals(mode));
        }
    }
    if !cfg!(unix) || tokens.pop_front().as_deref() != Some("--control") {
        return Err(INVALID.into());
    }
    let model = match tokens.pop_front().as_deref() {
        None => None,
        Some("--model") if tokens.len() == 1 => Some(
            tokens
                .pop_front()
                .filter(|s| valid_id(s) && !s.starts_with('-'))
                .ok_or(INVALID)?,
        ),
        _ => return Err(INVALID.into()),
    };
    let config = super::Control { model };
    Ok(if name == "serve" {
        Command::Serve(Some(config))
    } else {
        Command::Worker(config)
    })
}
