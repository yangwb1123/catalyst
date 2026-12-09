use std::io::{self, Write};

use serde::{Serialize, de::DeserializeOwned};
use sha2::{Digest, Sha256};

use super::{ProposalBoundGrantRequestContractError, invalid, profile};

struct BoundedCounter {
    maximum: usize,
    written: usize,
}

struct BoundedBuffer {
    maximum: usize,
    bytes: Vec<u8>,
}

impl Write for BoundedCounter {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        self.written = bounded_sum(self.written, bytes.len(), self.maximum)?;
        Ok(bytes.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl Write for BoundedBuffer {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        let next = bounded_sum(self.bytes.len(), bytes.len(), self.maximum)?;
        self.bytes
            .try_reserve(next - self.bytes.len())
            .map_err(|_| io::Error::other("bounded JSON allocation failed"))?;
        self.bytes.extend_from_slice(bytes);
        Ok(bytes.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

fn bounded_sum(current: usize, added: usize, maximum: usize) -> io::Result<usize> {
    let next = current
        .checked_add(added)
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidData, "JSON size overflow"))?;
    if next > maximum {
        Err(io::Error::new(
            io::ErrorKind::InvalidData,
            "JSON exceeds its document ceiling",
        ))
    } else {
        Ok(next)
    }
}

pub(super) fn premeasure<T: Serialize + ?Sized>(
    value: &T,
    maximum: usize,
) -> Result<usize, ProposalBoundGrantRequestContractError> {
    let mut counter = BoundedCounter {
        maximum,
        written: 0,
    };
    serde_json::to_writer(&mut counter, value)
        .map_err(|error| invalid(format!("bounded JSON measurement failed: {error}")))?;
    Ok(counter.written)
}

pub(super) fn canonical_with_max<T: Serialize + ?Sized>(
    value: &T,
    maximum: usize,
) -> Result<String, ProposalBoundGrantRequestContractError> {
    premeasure(value, maximum)?;
    let mut captured = BoundedBuffer {
        maximum,
        bytes: Vec::new(),
    };
    serde_json::to_writer(&mut captured, value)
        .map_err(|error| invalid(format!("bounded JSON capture failed: {error}")))?;
    profile::reject_duplicate_keys(&captured.bytes)?;
    let stable: serde_json::Value = serde_json::from_slice(&captured.bytes)
        .map_err(|error| invalid(format!("captured JSON failed to decode: {error}")))?;
    profile::validate(&stable)?;
    encode_canonical(&stable, maximum)
}

fn encode_canonical(
    value: &serde_json::Value,
    maximum: usize,
) -> Result<String, ProposalBoundGrantRequestContractError> {
    let mut output = BoundedBuffer {
        maximum,
        bytes: Vec::new(),
    };
    encode_value(value, &mut output)
        .map_err(|error| invalid(format!("canonical JSON encode failed: {error}")))?;
    String::from_utf8(output.bytes)
        .map_err(|error| invalid(format!("canonical JSON is not UTF-8: {error}")))
}

fn encode_value(value: &serde_json::Value, output: &mut BoundedBuffer) -> io::Result<()> {
    match value {
        serde_json::Value::Null => output.write_all(b"null"),
        serde_json::Value::Bool(true) => output.write_all(b"true"),
        serde_json::Value::Bool(false) => output.write_all(b"false"),
        serde_json::Value::Number(number) => output.write_all(number.to_string().as_bytes()),
        serde_json::Value::String(text) => {
            serde_json::to_writer(output, text).map_err(io::Error::other)
        }
        serde_json::Value::Array(items) => encode_array(items, output),
        serde_json::Value::Object(fields) => encode_object(fields, output),
    }
}

fn encode_array(values: &[serde_json::Value], output: &mut BoundedBuffer) -> io::Result<()> {
    output.write_all(b"[")?;
    for (index, value) in values.iter().enumerate() {
        if index > 0 {
            output.write_all(b",")?;
        }
        encode_value(value, output)?;
    }
    output.write_all(b"]")
}

fn encode_object(
    values: &serde_json::Map<String, serde_json::Value>,
    output: &mut BoundedBuffer,
) -> io::Result<()> {
    let mut keys = values.keys().collect::<Vec<_>>();
    keys.sort_unstable_by(|left, right| left.as_bytes().cmp(right.as_bytes()));
    output.write_all(b"{")?;
    for (index, key) in keys.into_iter().enumerate() {
        if index > 0 {
            output.write_all(b",")?;
        }
        serde_json::to_writer(&mut *output, key).map_err(io::Error::other)?;
        output.write_all(b":")?;
        encode_value(&values[key], output)?;
    }
    output.write_all(b"}")
}

pub(super) fn domain_digest<T: Serialize + ?Sized>(
    domain: &[u8],
    value: &T,
    maximum: usize,
) -> Result<String, ProposalBoundGrantRequestContractError> {
    let encoded = canonical_with_max(value, maximum)?;
    let mut hasher = Sha256::new();
    hasher.update(domain);
    hasher.update(encoded.as_bytes());
    Ok(crate::governance_contract::codec::lower_hex(
        &hasher.finalize(),
    ))
}

pub(super) fn digest_canonical(domain: &[u8], canonical: &str) -> String {
    let mut hasher = Sha256::new();
    hasher.update(domain);
    hasher.update(canonical.as_bytes());
    crate::governance_contract::codec::lower_hex(&hasher.finalize())
}

pub(super) fn decode_typed<T: DeserializeOwned + Serialize>(
    bytes: &[u8],
    maximum: usize,
) -> Result<T, ProposalBoundGrantRequestContractError> {
    if bytes.is_empty() || bytes.len() > maximum {
        return Err(invalid(format!("JSON byte length must be 1..={maximum}")));
    }
    profile::precheck(bytes)?;
    let typed: T = serde_json::from_slice(bytes)
        .map_err(|error| invalid(format!("invalid typed JSON: {error}")))?;
    if canonical_with_max(&typed, maximum)?.as_bytes() != bytes {
        return Err(invalid("input is not exact compact canonical JSON"));
    }
    Ok(typed)
}

/// Returns exact compact canonical JSON under the proposal-binding closure ceiling.
///
/// # Errors
///
/// Returns an error for unsupported JSON, frozen profile violations, or oversize.
pub fn canonical_json<T: Serialize + ?Sized>(
    value: &T,
) -> Result<String, ProposalBoundGrantRequestContractError> {
    canonical_with_max(value, super::MAX_CLOSURE_BYTES)
}
