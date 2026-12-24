//! A cursor locates a page in a specific local view. Its checksum prevents
//! accidental reuse in a different view. It never replaces fresh scope checks.
use super::{Error, Request, Result};
use base64::{Engine, engine::general_purpose::URL_SAFE_NO_PAD};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::path::Path;

pub(super) struct Scope(Sha256);

#[derive(Serialize, Deserialize)]
pub(super) enum Position {
    List(u64, String),
    Sequence(u64),
}

impl Scope {
    pub(super) fn new(database: &Path, project: &Path, id: &str) -> Self {
        let mut h = Sha256::new();
        h.update(b"forgeos.local-runtime.cursor/v1");
        for bytes in [
            database.as_os_str().as_encoded_bytes(),
            project.as_os_str().as_encoded_bytes(),
            id.as_bytes(),
        ] {
            h.update((bytes.len() as u64).to_be_bytes());
            h.update(bytes);
        }
        Self(h)
    }

    fn sum(&self, req: &Request, position: &[u8]) -> Result<[u8; 32]> {
        let mut h = self.0.clone();
        h.update(
            serde_json::to_vec(&(req.method, req.session(), req.run()))
                .map_err(|_| Error::InvalidRequest)?,
        );
        // Preserve checksums issued by the original observation methods.
        if req.method == super::request::Method::Tasks {
            h.update(serde_json::to_vec(&req.status()?).map_err(|_| Error::InvalidRequest)?);
        }
        h.update(position);
        Ok(h.finalize().into())
    }

    pub(super) fn encode(&self, req: &Request, position: &Position) -> Result<String> {
        let body = serde_json::to_vec(position).map_err(|_| Error::InvalidCursor)?;
        let mut bytes = self.sum(req, &body)?.to_vec();
        bytes.extend(body);
        Ok(URL_SAFE_NO_PAD.encode(bytes))
    }

    fn decode(&self, req: &Request, token: &str) -> Result<Position> {
        let bytes = URL_SAFE_NO_PAD
            .decode(token)
            .map_err(|_| Error::InvalidCursor)?;
        let (sum, body) = bytes.split_at_checked(32).ok_or(Error::InvalidCursor)?;
        if sum != self.sum(req, body)? {
            return Err(Error::InvalidCursor);
        }
        serde_json::from_slice(body).map_err(|_| Error::InvalidCursor)
    }

    pub(super) fn before(&self, req: &Request) -> Result<Option<(u64, String)>> {
        let Some(token) = req.cursor() else {
            return Ok(None);
        };
        match self.decode(req, token)? {
            Position::List(ms, id) if super::request::valid_id(&id) => Ok(Some((ms, id))),
            _ => Err(Error::InvalidCursor),
        }
    }

    pub(super) fn after(&self, req: &Request) -> Result<u64> {
        let Some(token) = req.cursor() else {
            return Ok(0);
        };
        match self.decode(req, token)? {
            Position::Sequence(seq) => Ok(seq),
            Position::List(..) => Err(Error::InvalidCursor),
        }
    }
}
