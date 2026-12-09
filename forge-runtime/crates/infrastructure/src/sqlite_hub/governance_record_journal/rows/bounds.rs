use std::io;

use rusqlite::{Connection, Row, params, types::ValueRef};

use crate::runtime_domain::{
    HubStoreError,
    governance_contract::{MAX_ARRAY_ITEMS, MAX_RECORD_BYTES, MAX_RECORD_SET_BYTES},
};

use super::error;

pub(super) fn batch_row_limit() -> i64 {
    i64::try_from(MAX_ARRAY_ITEMS + 1).expect("governance record cap fits SQLite")
}

/// Reads `SQLite` storage classes and physical byte lengths, never the payload.
pub(super) fn batch_footprint(
    connection: &Connection,
    batch_id: &str,
) -> Result<(usize, usize), HubStoreError> {
    let mut statement = connection
        .prepare(
            "SELECT canonical_record_bytes,
                CASE WHEN typeof(canonical_record_blob)='blob'
                     THEN length(canonical_record_blob) END
             FROM governance_records WHERE batch_id=?1
             ORDER BY batch_ordinal LIMIT ?2",
        )
        .map_err(error::read)?;
    let rows = statement
        .query_map(params![batch_id, batch_row_limit()], |row| {
            Ok((row.get::<_, i64>(0)?, row.get::<_, Option<i64>>(1)?))
        })
        .map_err(error::read)?;
    let (mut count, mut bytes) = (0, 0_usize);
    for row in rows {
        let (declared, physical) = row.map_err(error::read)?;
        count += 1;
        bytes += record_size(declared, physical)?;
        if count > MAX_ARRAY_ITEMS || bytes + count + 1 > MAX_RECORD_SET_BYTES {
            return Err(error::corrupt(
                "stored governance batch exceeds physical bounds",
            ));
        }
    }
    if count == 0 {
        return Err(error::corrupt("stored governance batch is empty"));
    }
    Ok((count, bytes))
}

fn record_size(declared: i64, physical: Option<i64>) -> Result<usize, HubStoreError> {
    let physical =
        physical.ok_or_else(|| error::corrupt("stored canonical record is not a BLOB"))?;
    let size = error::stored_usize(physical, "physical canonical record byte count")?;
    if !(1..=MAX_RECORD_BYTES).contains(&size) {
        return Err(error::corrupt(
            "physical canonical record BLOB exceeds its byte bound",
        ));
    }
    if declared != physical {
        return Err(error::corrupt(
            "physical canonical record BLOB length differs from declared length",
        ));
    }
    Ok(size)
}

pub(super) fn text(row: &Row<'_>, index: usize, max: usize) -> rusqlite::Result<String> {
    let value = row.get_ref(index)?;
    if let ValueRef::Text(bytes) = value
        && (1..=max).contains(&bytes.len())
        && let Ok(value) = std::str::from_utf8(bytes)
    {
        return Ok(value.to_owned());
    }
    Err(invalid_column(index, value))
}

pub(super) fn blob(row: &Row<'_>, index: usize, max: usize) -> rusqlite::Result<Vec<u8>> {
    let value = row.get_ref(index)?;
    if let ValueRef::Blob(bytes) = value
        && (1..=max).contains(&bytes.len())
    {
        return Ok(bytes.to_vec());
    }
    Err(invalid_column(index, value))
}

pub(super) fn record_blob(row: &Row<'_>, index: usize, declared: i64) -> rusqlite::Result<Vec<u8>> {
    let value = row.get_ref(index)?;
    if let ValueRef::Blob(bytes) = value
        && (1..=MAX_RECORD_BYTES).contains(&bytes.len())
        && usize::try_from(declared) == Ok(bytes.len())
    {
        return Ok(bytes.to_vec());
    }
    Err(invalid_column(index, value))
}

fn invalid_column(index: usize, value: ValueRef<'_>) -> rusqlite::Error {
    rusqlite::Error::FromSqlConversionFailure(
        index,
        value.data_type(),
        io::Error::new(
            io::ErrorKind::InvalidData,
            "governance storage column violates its type or byte bound",
        )
        .into(),
    )
}
