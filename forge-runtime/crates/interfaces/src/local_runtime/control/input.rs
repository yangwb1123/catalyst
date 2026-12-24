use super::{Control, Error, Result};
use crate::local_runtime::request::{Field, valid_id, valid_request_id};
use serde::Deserialize;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct Input {
    v: u8,
    pub id: String,
    pub method: String,
    #[serde(default)]
    key: Field<String>,
    #[serde(default)]
    title: Field<String>,
    #[serde(default)]
    conversation_id: Field<String>,
    #[serde(default)]
    prompt: Field<String>,
    #[serde(default)]
    read_path: Field<String>,
    #[serde(default)]
    run_id: Field<String>,
    #[serde(default)]
    after_sequence: Field<u64>,
}

pub(super) enum Action<'a> {
    Create(&'a str, &'a str),
    Submit(Submission<'a>),
    Result(Target<'a>),
    Cancel(Target<'a>),
    Resume(Target<'a>, u64),
}

pub(super) struct Submission<'a> {
    pub session: &'a str,
    pub key: &'a str,
    pub prompt: &'a str,
    pub path: Option<&'a str>,
}

pub(super) struct Target<'a> {
    pub session: &'a str,
    pub run: &'a str,
}

impl Input {
    pub fn parse(line: &[u8]) -> Result<Self> {
        let input: Self = serde_json::from_slice(line).map_err(|_| Error::InvalidRequest)?;
        if !valid_request_id(&input.id) {
            return Err(Error::InvalidRequest);
        }
        Ok(input)
    }

    pub fn action(&self, config: &Control) -> Result<Action<'_>> {
        if self.v != 1 {
            return Err(Error::InvalidRequest);
        }
        let fields = (
            self.method.as_str(),
            self.key.0.as_deref(),
            self.title.0.as_deref(),
            self.conversation_id.0.as_deref(),
            self.prompt.0.as_deref(),
            self.read_path.0.as_deref(),
            self.run_id.0.as_deref(),
            self.after_sequence.0,
        );
        match fields {
            ("create_session", Some(key), Some(title), None, None, None, None, None)
                if valid_id(key)
                    && !title.trim().is_empty()
                    && title.len() <= 256
                    && !title.chars().any(char::is_control) =>
            {
                Ok(Action::Create(key, title))
            }
            ("submit", Some(key), None, Some(session), Some(prompt), path, None, None)
                if valid_id(key)
                    && valid_id(session)
                    && !prompt.trim().is_empty()
                    && !prompt.contains('\0')
                    && path.is_none() == config.model.is_some()
                    && path.is_none_or(valid_path) =>
            {
                Ok(Action::Submit(Submission {
                    session,
                    key,
                    prompt,
                    path,
                }))
            }
            (method, None, None, Some(session), None, None, Some(run), seq)
                if valid_id(session) && valid_id(run) =>
            {
                let target = Target { session, run };
                match (method, seq) {
                    ("result", None) => Ok(Action::Result(target)),
                    ("cancel", None) => Ok(Action::Cancel(target)),
                    ("resume", Some(n)) if n > 0 => Ok(Action::Resume(target, n)),
                    _ => Err(Error::InvalidRequest),
                }
            }
            _ => Err(Error::InvalidRequest),
        }
    }
}

pub(super) fn valid_path(path: &str) -> bool {
    path.len() <= 4096
        && !path.trim().is_empty()
        && !path.contains(['\\', ':'])
        && !path.chars().any(char::is_control)
        && !path.split('/').any(|part| matches!(part, "" | "." | ".."))
}
