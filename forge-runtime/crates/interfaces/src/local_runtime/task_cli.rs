//! One-shot clients of the same control protocol. Submit reads a bounded
//! UTF-8 prompt from stdin so prompt text never becomes a process argument.
use super::{Control, Error, Result, Service, control, request::valid_id, wire};
use serde_json::{Value, json};
use std::{
    collections::VecDeque,
    io::{self, Read, Write},
};

const INVALID: &str =
    "invalid runtime task arguments. Check the IDs, profile and confirmation flags.";

#[derive(Debug, Eq, PartialEq)]
pub(crate) struct TaskCommand {
    config: Control,
    request: Value,
}

type Parsed<T> = std::result::Result<T, String>;

fn identifier(tokens: &mut VecDeque<String>) -> Parsed<String> {
    tokens
        .pop_front()
        .filter(|s| valid_id(s) && !s.starts_with('-'))
        .ok_or_else(|| INVALID.into())
}

impl TaskCommand {
    pub(super) fn parse(method: &str, tokens: &mut VecDeque<String>) -> Parsed<Self> {
        if !cfg!(unix) {
            return Err("runtime task control requires Unix".into());
        }
        let session = identifier(tokens)?;
        let mut request = json!({"v":1,"id":"cli","method":method,"conversation_id":session});
        if method != "submit" {
            request["run_id"] = Value::String(identifier(tokens)?);
        }
        let model = match method {
            "submit" => submit(tokens, &mut request)?,
            "resume" => resume(tokens, &mut request)?,
            "result" => None,
            "cancel" if tokens.pop_front().as_deref() == Some("--confirm") => None,
            _ => return Err(INVALID.into()),
        };
        if !tokens.is_empty() {
            return Err(INVALID.into());
        }
        Ok(Self {
            config: Control { model },
            request,
        })
    }

    pub(super) fn execute(&self, service: &mut Service, out: &mut impl Write) -> io::Result<bool> {
        match self.frame(io::stdin().lock()) {
            Ok(bytes) => control::handle(service, &self.config, &bytes, out),
            Err(error) => wire::failure(out, Some("cli"), error),
        }
    }

    fn frame(&self, input: impl Read) -> Result<Vec<u8>> {
        let mut request = self.request.clone();
        if request["method"] == "submit" {
            let mut prompt = Vec::new();
            input
                .take(wire::INPUT_LIMIT as u64)
                .read_to_end(&mut prompt)
                .map_err(|_| Error::Unavailable)?;
            if prompt.len() == wire::INPUT_LIMIT {
                return Err(Error::RequestTooLarge);
            }
            request["prompt"] =
                Value::String(String::from_utf8(prompt).map_err(|_| Error::InvalidRequest)?);
        }
        let bytes = serde_json::to_vec(&request).map_err(|_| Error::InvalidRequest)?;
        if bytes.len() + 1 > wire::INPUT_LIMIT {
            return Err(Error::RequestTooLarge);
        }
        Ok(bytes)
    }
}

fn submit(tokens: &mut VecDeque<String>, request: &mut Value) -> Parsed<Option<String>> {
    let mut model = None;
    while let Some(option) = tokens.pop_front() {
        match option.as_str() {
            "--key" if request.get("key").is_none() => request["key"] = identifier(tokens)?.into(),
            "--read" if model.is_none() && request.get("read_path").is_none() => {
                let path = tokens
                    .pop_front()
                    .filter(|s| !s.starts_with('-'))
                    .ok_or(INVALID)?;
                request["read_path"] = path.into();
            }
            "--model" if model.is_none() && request.get("read_path").is_none() => {
                model = Some(identifier(tokens)?);
            }
            "-" if request.get("key").is_some()
                && (model.is_some() || request.get("read_path").is_some()) =>
            {
                return Ok(model);
            }
            _ => return Err(INVALID.into()),
        }
    }
    Err(INVALID.into())
}

fn resume(tokens: &mut VecDeque<String>, request: &mut Value) -> Parsed<Option<String>> {
    let mut model = None;
    let mut confirmed = false;
    while let Some(option) = tokens.pop_front() {
        match option.as_str() {
            "--after-sequence" if request.get("after_sequence").is_none() => {
                let seq = tokens
                    .pop_front()
                    .filter(|s| s.bytes().all(|b| b.is_ascii_digit()))
                    .and_then(|s| s.parse::<u64>().ok())
                    .filter(|n| *n > 0)
                    .ok_or(INVALID)?;
                request["after_sequence"] = Value::from(seq);
            }
            "--model" if model.is_none() => model = Some(identifier(tokens)?),
            "--confirm" if !confirmed => confirmed = true,
            _ => return Err(INVALID.into()),
        }
    }
    if !confirmed || request.get("after_sequence").is_none() {
        return Err(INVALID.into());
    }
    Ok(model)
}
