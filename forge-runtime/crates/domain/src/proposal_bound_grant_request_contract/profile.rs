use serde_json::Value;

use super::{ProposalBoundGrantRequestContractError, invalid};

const MAX_DEPTH: usize = 18;
const MAX_FIELDS: usize = 64;
const MAX_ARRAY_ITEMS: usize = 256;
const MAX_STRING_BYTES: usize = 16_384;

pub(super) fn validate(value: &Value) -> Result<(), ProposalBoundGrantRequestContractError> {
    validate_at(value, 1)
}

fn validate_at(value: &Value, depth: usize) -> Result<(), ProposalBoundGrantRequestContractError> {
    if depth > MAX_DEPTH {
        return Err(invalid("JSON depth exceeds 18"));
    }
    match value {
        Value::Null | Value::Bool(_) => Ok(()),
        Value::Number(number) if number.as_i64().is_some() => Ok(()),
        Value::Number(_) => Err(invalid("JSON number is outside signed int64")),
        Value::String(text) => validate_text(text),
        Value::Array(items) => validate_array(items, depth),
        Value::Object(fields) => validate_object(fields, depth),
    }
}

fn validate_array(
    items: &[Value],
    depth: usize,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    if items.len() > MAX_ARRAY_ITEMS {
        return Err(invalid("JSON array exceeds 256 items"));
    }
    items
        .iter()
        .try_for_each(|item| validate_at(item, depth + 1))
}

fn validate_object(
    fields: &serde_json::Map<String, Value>,
    depth: usize,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    if fields.len() > MAX_FIELDS {
        return Err(invalid("JSON object exceeds 64 fields"));
    }
    for (key, value) in fields {
        validate_key(key)?;
        validate_at(value, depth + 1)?;
    }
    Ok(())
}

fn validate_key(value: &str) -> Result<(), ProposalBoundGrantRequestContractError> {
    let valid = !value.is_empty()
        && value
            .bytes()
            .all(|byte| byte.is_ascii_lowercase() || byte.is_ascii_digit() || byte == b'_')
        && value.as_bytes()[0].is_ascii_lowercase();
    if valid {
        Ok(())
    } else {
        Err(invalid("object key must be ASCII snake_case"))
    }
}

fn validate_text(value: &str) -> Result<(), ProposalBoundGrantRequestContractError> {
    if value.len() > MAX_STRING_BYTES {
        return Err(invalid("string exceeds 16384 UTF-8 bytes"));
    }
    if value.chars().any(forbidden_scalar) {
        Err(invalid("string contains a forbidden Unicode scalar"))
    } else {
        Ok(())
    }
}

fn forbidden_scalar(value: char) -> bool {
    matches!(
        value,
        '\u{0000}'..='\u{001f}'
            | '\u{007f}'..='\u{009f}'
            | '\u{061c}'
            | '\u{200e}'..='\u{200f}'
            | '\u{2028}'..='\u{202e}'
            | '\u{2066}'..='\u{2069}'
    )
}

mod captured {
    use std::{collections::HashSet, fmt};

    use serde::de::{self, DeserializeSeed, MapAccess, SeqAccess, Visitor};

    #[derive(Clone, Copy)]
    struct BoundedJson {
        depth: usize,
    }

    impl<'de> DeserializeSeed<'de> for BoundedJson {
        type Value = ();

        fn deserialize<D: de::Deserializer<'de>>(self, decoder: D) -> Result<(), D::Error> {
            if self.depth > super::MAX_DEPTH {
                return Err(de::Error::custom("JSON depth exceeds 18"));
            }
            decoder.deserialize_any(self)
        }
    }

    impl<'de> Visitor<'de> for BoundedJson {
        type Value = ();

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("bounded JSON with unique object keys")
        }

        fn visit_bool<E: de::Error>(self, _: bool) -> Result<(), E> {
            Ok(())
        }

        fn visit_i64<E: de::Error>(self, _: i64) -> Result<(), E> {
            Ok(())
        }

        fn visit_u64<E: de::Error>(self, _: u64) -> Result<(), E> {
            Ok(())
        }

        fn visit_f64<E: de::Error>(self, _: f64) -> Result<(), E> {
            Ok(())
        }

        fn visit_str<E: de::Error>(self, value: &str) -> Result<(), E> {
            super::validate_text(value).map_err(de::Error::custom)
        }

        fn visit_unit<E: de::Error>(self) -> Result<(), E> {
            Ok(())
        }

        fn visit_seq<A: SeqAccess<'de>>(self, mut sequence: A) -> Result<(), A::Error> {
            let child = BoundedJson {
                depth: self.depth + 1,
            };
            let mut count = 0;
            while sequence.next_element_seed(child)?.is_some() {
                count += 1;
                if count > super::MAX_ARRAY_ITEMS {
                    return Err(de::Error::custom("JSON array exceeds 256 items"));
                }
            }
            Ok(())
        }

        fn visit_map<A: MapAccess<'de>>(self, mut object: A) -> Result<(), A::Error> {
            let mut keys = HashSet::new();
            while let Some(key) = object.next_key::<String>()? {
                super::validate_key(&key).map_err(de::Error::custom)?;
                if !keys.insert(key) {
                    return Err(de::Error::custom("duplicate JSON object key"));
                }
                if keys.len() > super::MAX_FIELDS {
                    return Err(de::Error::custom("JSON object exceeds 64 fields"));
                }
                object.next_value_seed(BoundedJson {
                    depth: self.depth + 1,
                })?;
            }
            Ok(())
        }
    }

    pub(super) fn reject(bytes: &[u8]) -> Result<(), serde_json::Error> {
        let mut decoder = serde_json::Deserializer::from_slice(bytes);
        BoundedJson { depth: 1 }.deserialize(&mut decoder)?;
        decoder.end()
    }
}

fn precheck_lexical_bounds(bytes: &[u8]) -> Result<(), ProposalBoundGrantRequestContractError> {
    let mut in_string = false;
    let mut escaped = false;
    let mut raw_length = 0;
    let mut nodes = 1;
    for byte in bytes {
        if !in_string {
            if *byte == b'"' {
                in_string = true;
                raw_length = 0;
            } else if matches!(*byte, b'{' | b'[' | b',') {
                nodes += 1;
            }
        } else if escaped {
            escaped = false;
            raw_length += 1;
        } else if *byte == b'\\' {
            escaped = true;
            raw_length += 1;
        } else if *byte == b'"' {
            in_string = false;
        } else {
            raw_length += 1;
        }
        if raw_length > 2 * MAX_STRING_BYTES {
            return Err(invalid("encoded JSON string exceeds its bounded ceiling"));
        }
        if nodes > super::MAX_JSON_NODES {
            return Err(invalid("JSON exceeds 1000000 aggregate nodes"));
        }
    }
    Ok(())
}

pub(super) fn precheck(bytes: &[u8]) -> Result<(), ProposalBoundGrantRequestContractError> {
    precheck_lexical_bounds(bytes)?;
    captured::reject(bytes)
        .map_err(|error| invalid(format!("captured JSON profile validation failed: {error}")))
}

pub(super) fn reject_duplicate_keys(
    bytes: &[u8],
) -> Result<(), ProposalBoundGrantRequestContractError> {
    precheck(bytes)
}
