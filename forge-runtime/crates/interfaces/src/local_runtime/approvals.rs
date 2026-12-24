//! Dedicated local operator pipes. Only the startup flag selects a protocol.
//! The observer, controller and worker cannot delegate incoming frames here.
use super::{
    ApprovalMode, CapStdAgentWorkspace, Error, Result,
    request::{Field, valid_request_id},
    wire,
};
use crate::{
    args::Args,
    changes::{self, Approval, CommandReview},
};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::io::{self, BufRead, Write};

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct PatchInput {
    v: u8,
    id: String,
    method: String,
    #[serde(default)]
    all: Field<bool>,
    #[serde(default)]
    checkpoint_id: Field<String>,
    #[serde(default)]
    patch: Field<bool>,
    #[serde(default)]
    patch_sha256: Field<String>,
    #[serde(default)]
    confirm: Field<bool>,
}

impl PatchInput {
    fn command(&self) -> Result<Approval> {
        if self.v != 1 {
            return Err(Error::InvalidRequest);
        }
        let fields = (
            self.method.as_str(),
            self.all.0,
            self.checkpoint_id.0.as_deref(),
            self.patch.0,
            self.patch_sha256.0.as_deref(),
            self.confirm.0,
        );
        match fields {
            ("approvals", all, None, None, None, None) => Ok(Approval::List {
                all: all.unwrap_or(false),
            }),
            ("approval", None, Some(id), patch, None, None) if changes::valid_id(id) => {
                Ok(Approval::Show {
                    id: id.into(),
                    patch: patch.unwrap_or(false),
                })
            }
            (op, None, Some(id), None, Some(digest), Some(true))
                if changes::valid_id(id) && changes::is_hex(digest, 64) =>
            {
                let id = id.to_owned();
                let digest = digest.to_owned();
                match op {
                    "request_approval" => Ok(Approval::Request { id, digest }),
                    "approve" => Ok(Approval::Approve { id, digest }),
                    "reject" => Ok(Approval::Reject { id, digest }),
                    _ => Err(Error::InvalidRequest),
                }
            }
            _ => Err(Error::InvalidRequest),
        }
    }
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct CommandInput {
    v: u8,
    id: String,
    method: String,
    #[serde(default)]
    all: Field<bool>,
    #[serde(default)]
    command_id: Field<String>,
    #[serde(default)]
    command_sha256: Field<String>,
    #[serde(default)]
    confirm: Field<bool>,
}

impl CommandInput {
    fn command(&self) -> Result<CommandReview> {
        if self.v != 1 {
            return Err(Error::InvalidRequest);
        }
        let fields = (
            self.method.as_str(),
            self.all.0,
            self.command_id.0.as_deref(),
            self.command_sha256.0.as_deref(),
            self.confirm.0,
        );
        match fields {
            ("commands", all, None, None, None) => Ok(CommandReview::List {
                all: all.unwrap_or(false),
            }),
            ("command", None, Some(id), None, None) if CommandReview::valid_id(id) => {
                Ok(CommandReview::Show { id: id.into() })
            }
            (op @ ("approve" | "reject"), None, Some(id), Some(digest), Some(true))
                if CommandReview::valid_id(id) && changes::is_hex(digest, 64) =>
            {
                Ok(CommandReview::Decide {
                    id: id.into(),
                    digest: digest.into(),
                    approve: op == "approve",
                })
            }
            _ => Err(Error::InvalidRequest),
        }
    }
}

enum Operation {
    Patch(Approval),
    Command(CommandReview),
}

struct Request {
    id: String,
    method: String,
    operation: Result<Operation>,
}

fn parse(mode: ApprovalMode, line: &[u8]) -> Result<Request> {
    let request = match mode {
        ApprovalMode::Patches => {
            let input: PatchInput =
                serde_json::from_slice(line).map_err(|_| Error::InvalidRequest)?;
            Request {
                operation: input.command().map(Operation::Patch),
                id: input.id,
                method: input.method,
            }
        }
        ApprovalMode::Commands => {
            let input: CommandInput =
                serde_json::from_slice(line).map_err(|_| Error::InvalidRequest)?;
            Request {
                operation: input.command().map(Operation::Command),
                id: input.id,
                method: input.method,
            }
        }
    };
    if !valid_request_id(&request.id) {
        return Err(Error::InvalidRequest);
    }
    Ok(request)
}

#[derive(Serialize)]
struct Response<'a> {
    v: u8,
    id: &'a str,
    ok: bool,
    method: &'a str,
    data: &'a Value,
}

// Git patches can exceed the pipe's reply budget, particularly after JSON
// escaping. Stop before allocating a second full patch or writing a prefix.
struct Frame(Vec<u8>);

impl Write for Frame {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        if self.0.len() + bytes.len() >= wire::OUTPUT_LIMIT {
            return Err(io::ErrorKind::FileTooLarge.into());
        }
        self.0.extend_from_slice(bytes);
        Ok(bytes.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

fn workspace(args: &Args) -> Option<CapStdAgentWorkspace> {
    CapStdAgentWorkspace::open_selected(args.project.as_deref()?).ok()
}

fn dispatch(
    args: &Args,
    original: Option<&CapStdAgentWorkspace>,
    req: &Request,
) -> Result<Vec<u8>> {
    let operation = req.operation.as_ref().map_err(|e| *e)?;
    let root = original.ok_or(Error::Unavailable)?;
    let current = workspace(args).ok_or(Error::Unavailable)?;
    if root.canonical_path() != current.canonical_path()
        || root.workspace_identity() != current.workspace_identity()
    {
        return Err(Error::Unavailable);
    }
    // Only a trusted local command's fixed diagnostic code may cross the
    // pipe. In particular retain manual-reconciliation errors after a write.
    let result = match operation {
        Operation::Patch(action) => changes::execute_approval(args, action, root),
        Operation::Command(action) => action.execute(args, root),
    };
    let data = match result {
        Ok(data) => data,
        Err(code) => {
            return serde_json::to_vec(&json!({"v":1,"id":req.id,"ok":false,"error":code}))
                .map_err(|_| Error::InvalidState);
        }
    };
    let response = Response {
        v: 1,
        id: &req.id,
        ok: true,
        method: &req.method,
        data: &data,
    };
    let mut frame = Frame(Vec::new());
    serde_json::to_writer(&mut frame, &response).map_err(|_| Error::ResultTooLarge)?;
    Ok(frame.0)
}

pub(super) fn serve(
    args: &Args,
    mode: ApprovalMode,
    mut input: impl BufRead,
    out: &mut impl Write,
) -> io::Result<bool> {
    // Keep the selected descriptor alive across requests. If its initial
    // binding fails, a new directory at the same path cannot activate it.
    let original = workspace(args);
    while let Some(frame) = wire::frame(&mut input)? {
        let req = frame.and_then(|line| parse(mode, &line));
        match req {
            Ok(request) => match dispatch(args, original.as_ref(), &request) {
                Ok(bytes) => wire::emit(out, &bytes)?,
                Err(error) => {
                    wire::failure(out, Some(&request.id), error)?;
                }
            },
            Err(error) => {
                wire::failure(out, None, error)?;
            }
        }
    }
    Ok(true)
}
