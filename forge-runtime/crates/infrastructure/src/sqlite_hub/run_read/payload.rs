use rusqlite::{Row, types::ValueRef};

/// Borrow only `SQLite` TEXT; preserve the ordinary String column type errors.
pub(super) fn bytes<'row>(row: &'row Row<'_>, index: usize) -> rusqlite::Result<&'row [u8]> {
    match row.get_ref(index)? {
        ValueRef::Text(bytes) => Ok(bytes),
        value => Err(rusqlite::Error::InvalidColumnType(
            index,
            row.as_ref().column_name(index)?.into(),
            value.data_type(),
        )),
    }
}

pub(super) fn text<'row>(
    row: &'row Row<'_>,
    index: usize,
    maximum: usize,
    message: &str,
) -> rusqlite::Result<&'row str> {
    let bytes = bytes(row, index)?;
    if bytes.len() > maximum {
        return Err(conversion_error(index, message));
    }
    utf8(bytes, index)
}

pub(super) fn utf8(bytes: &[u8], index: usize) -> rusqlite::Result<&str> {
    std::str::from_utf8(bytes).map_err(|error| rusqlite::Error::Utf8Error(index, error))
}

pub(super) fn conversion_error(index: usize, message: &str) -> rusqlite::Error {
    rusqlite::Error::FromSqlConversionFailure(
        index,
        rusqlite::types::Type::Text,
        Box::new(std::io::Error::new(
            std::io::ErrorKind::InvalidData,
            message.to_owned(),
        )),
    )
}
