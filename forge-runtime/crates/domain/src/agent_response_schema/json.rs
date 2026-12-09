use serde::{
    Deserialize,
    de::{self, DeserializeSeed, MapAccess, SeqAccess, Visitor},
};
use serde_json::{Map, Number, Value};
use std::fmt;

use super::{
    MAX_AGENT_RESPONSE_ANSWER_BYTES, MAX_AGENT_RESPONSE_ARRAY_ITEMS,
    MAX_AGENT_RESPONSE_OBJECT_FIELDS, MAX_AGENT_RESPONSE_SCHEMA_BYTES,
};

#[derive(Clone, Copy)]
pub(super) struct Limits {
    bytes: usize,
    depth: usize,
    nodes: usize,
}

impl Limits {
    // A valid 128-node schema has at most 767 JSON values in this subset.
    pub(super) const SCHEMA: Self = Self {
        bytes: MAX_AGENT_RESPONSE_SCHEMA_BYTES,
        depth: 32,
        nodes: 1_024,
    };
    pub(super) const ANSWER: Self = Self {
        bytes: MAX_AGENT_RESPONSE_ANSWER_BYTES,
        depth: 8,
        nodes: 4_096,
    };
}

pub(super) fn decode(bytes: &[u8], limits: Limits) -> Result<Value, ()> {
    if bytes.is_empty() || bytes.len() > limits.bytes {
        return Err(());
    }
    precheck_depth(bytes, limits.depth)?;
    let mut budget = Budget {
        remaining: limits.nodes,
        depth: limits.depth,
    };
    let mut decoder = serde_json::Deserializer::from_slice(bytes);
    let value = ValueSeed {
        budget: &mut budget,
        depth: 1,
        admitted: true,
    }
    .deserialize(&mut decoder)
    .map_err(|_| ())?;
    decoder.end().map_err(|_| ())?;
    Ok(value)
}

fn precheck_depth(bytes: &[u8], maximum: usize) -> Result<(), ()> {
    let (mut depth, mut quoted, mut escaped) = (0_usize, false, false);
    for byte in bytes {
        if quoted {
            if escaped {
                escaped = false;
            } else if *byte == b'\\' {
                escaped = true;
            } else if *byte == b'"' {
                quoted = false;
            }
        } else if *byte == b'"' {
            quoted = true;
        } else if matches!(*byte, b'{' | b'[') {
            depth += 1;
            if depth > maximum {
                return Err(());
            }
        } else if matches!(*byte, b'}' | b']') {
            depth = depth.saturating_sub(1);
        }
    }
    Ok(())
}

struct Budget {
    remaining: usize,
    depth: usize,
}

struct ValueSeed<'a> {
    budget: &'a mut Budget,
    depth: usize,
    admitted: bool,
}

impl<'de> DeserializeSeed<'de> for ValueSeed<'_> {
    type Value = Value;

    fn deserialize<D: de::Deserializer<'de>>(self, decoder: D) -> Result<Value, D::Error> {
        if !self.admitted || self.depth > self.budget.depth || self.budget.remaining == 0 {
            return Err(de::Error::custom("JSON budget exceeded"));
        }
        self.budget.remaining -= 1;
        decoder.deserialize_any(ValueVisitor {
            budget: self.budget,
            depth: self.depth,
        })
    }
}

struct KeySeed {
    admitted: bool,
}

impl<'de> DeserializeSeed<'de> for KeySeed {
    type Value = String;

    fn deserialize<D: de::Deserializer<'de>>(self, decoder: D) -> Result<String, D::Error> {
        if !self.admitted {
            return Err(de::Error::custom("JSON object field budget exceeded"));
        }
        String::deserialize(decoder)
    }
}

struct ValueVisitor<'a> {
    budget: &'a mut Budget,
    depth: usize,
}

impl<'de> Visitor<'de> for ValueVisitor<'_> {
    type Value = Value;

    fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str("bounded JSON with unique object keys")
    }

    fn visit_bool<E: de::Error>(self, value: bool) -> Result<Value, E> {
        Ok(Value::Bool(value))
    }

    fn visit_i64<E: de::Error>(self, value: i64) -> Result<Value, E> {
        Ok(Value::Number(value.into()))
    }

    fn visit_u64<E: de::Error>(self, value: u64) -> Result<Value, E> {
        Ok(Value::Number(value.into()))
    }

    fn visit_f64<E: de::Error>(self, value: f64) -> Result<Value, E> {
        Number::from_f64(value)
            .map(Value::Number)
            .ok_or_else(|| E::custom("non-finite JSON number"))
    }

    fn visit_str<E: de::Error>(self, value: &str) -> Result<Value, E> {
        Ok(Value::String(value.to_owned()))
    }

    fn visit_string<E: de::Error>(self, value: String) -> Result<Value, E> {
        Ok(Value::String(value))
    }

    fn visit_none<E: de::Error>(self) -> Result<Value, E> {
        Ok(Value::Null)
    }

    fn visit_unit<E: de::Error>(self) -> Result<Value, E> {
        Ok(Value::Null)
    }

    fn visit_seq<A: SeqAccess<'de>>(self, mut sequence: A) -> Result<Value, A::Error> {
        let mut values = Vec::new();
        while let Some(value) = sequence.next_element_seed(ValueSeed {
            budget: &mut *self.budget,
            depth: self.depth + 1,
            admitted: values.len() < MAX_AGENT_RESPONSE_ARRAY_ITEMS,
        })? {
            values.push(value);
        }
        Ok(Value::Array(values))
    }

    fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Value, A::Error> {
        let mut values = Map::new();
        while let Some(key) = map.next_key_seed(KeySeed {
            admitted: values.len() < MAX_AGENT_RESPONSE_OBJECT_FIELDS,
        })? {
            if values.contains_key(&key) {
                return Err(de::Error::custom(
                    "JSON object budget or unique key violated",
                ));
            }
            let value = map.next_value_seed(ValueSeed {
                budget: &mut *self.budget,
                depth: self.depth + 1,
                admitted: true,
            })?;
            values.insert(key, value);
        }
        Ok(Value::Object(values))
    }
}
