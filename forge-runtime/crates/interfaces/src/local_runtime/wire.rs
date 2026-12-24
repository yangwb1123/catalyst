use super::{Error, Request, Result, Service, pages::Page, request::Method};
use serde::Serialize;
use std::io::{self, BufRead, Read, Write};

pub(super) const INPUT_LIMIT: usize = 16 * 1024;
pub(super) const OUTPUT_LIMIT: usize = 128 * 1024;

#[derive(Serialize)]
struct Response<'a> {
    v: u8,
    id: &'a str,
    ok: bool,
    method: Method,
    project_id: &'a str,
    data: &'a Page,
}

#[derive(Serialize)]
struct Failure<'a> {
    v: u8,
    id: Option<&'a str>,
    ok: bool,
    error: Error,
}

pub(super) fn emit(out: &mut impl Write, encoded: &[u8]) -> io::Result<()> {
    out.write_all(encoded)?;
    out.write_all(b"\n")?;
    out.flush()
}

pub(super) fn failure(out: &mut impl Write, id: Option<&str>, error: Error) -> io::Result<bool> {
    let bytes = serde_json::to_vec(&Failure {
        v: 1,
        id,
        ok: false,
        error,
    })?;
    emit(out, &bytes)?;
    Ok(false)
}

fn respond(service: &mut Service, req: &Request) -> Result<(Vec<u8>, Page)> {
    req.validate()?;
    let runtime = service.connect()?;
    let page = runtime.read(req)?;
    let response = Response {
        v: 1,
        id: &req.id,
        ok: true,
        method: req.method,
        project_id: runtime.reader.project_id(),
        data: &page,
    };
    let encoded = serde_json::to_vec(&response).map_err(|_| Error::InvalidState)?;
    if encoded.len() + 1 > OUTPUT_LIMIT {
        return Err(Error::InvalidState);
    }
    Ok((encoded, page))
}

pub(super) fn read(
    service: &mut Service,
    request: &Request,
    follow: bool,
    out: &mut impl Write,
) -> io::Result<bool> {
    let mut req = request.clone();
    loop {
        let (bytes, page) = match respond(service, &req) {
            Ok(result) => result,
            Err(error) => {
                let id = req.valid_request_id().then_some(req.id.as_str());
                return failure(out, id, error);
            }
        };
        emit(out, &bytes)?;
        match page.continuation() {
            Some(cursor) if follow => req.advance(cursor),
            _ => return Ok(true),
        }
    }
}

// Drain oversized inputs without buffering the rest of the line or treating
// its suffix as another request. EOF never commits a partial request.
pub(super) fn frame(input: &mut impl BufRead) -> io::Result<Option<Result<Vec<u8>>>> {
    let mut line = Vec::new();
    let size = input
        .by_ref()
        .take(INPUT_LIMIT as u64 + 1)
        .read_until(b'\n', &mut line)?;
    if size == 0 {
        return Ok(None);
    }
    if size > INPUT_LIMIT {
        if !line.ends_with(b"\n") {
            input.skip_until(b'\n')?;
        }
        return Ok(Some(Err(Error::RequestTooLarge)));
    }
    if line.pop() != Some(b'\n') || !line.trim_ascii_start().starts_with(b"{") {
        return Ok(Some(Err(Error::InvalidRequest)));
    }
    Ok(Some(Ok(line)))
}

pub(super) fn serve(
    service: &mut Service,
    control: Option<&super::Control>,
    mut input: impl BufRead,
    out: &mut impl Write,
) -> io::Result<bool> {
    while let Some(request) = frame(&mut input)? {
        match request {
            Ok(line) => match serde_json::from_slice(&line) {
                Ok(req) => read(service, &req, false, out)?,
                Err(_) => {
                    if let Some(config) = control {
                        super::control::handle(service, config, &line, out)?
                    } else {
                        failure(out, None, Error::InvalidRequest)?
                    }
                }
            },
            Err(error) => failure(out, None, error)?,
        };
    }
    Ok(true)
}
