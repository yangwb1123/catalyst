use serde_json::{Map, Value};
use std::collections::{BTreeMap, BTreeSet};

use super::{
    MAX_AGENT_RESPONSE_OBJECT_FIELDS, MAX_AGENT_RESPONSE_SCHEMA_DEPTH,
    MAX_AGENT_RESPONSE_SCHEMA_NODES,
};

#[derive(Clone, Debug)]
pub(super) enum SchemaNode {
    Object(BTreeMap<String, Self>),
    Array(Box<Self>),
    String,
    Boolean,
    Null,
    Number,
}

pub(super) fn compile(value: &Value) -> Result<SchemaNode, ()> {
    let mut remaining = MAX_AGENT_RESPONSE_SCHEMA_NODES;
    let schema = compile_node(value, 1, &mut remaining)?;
    if !matches!(schema, SchemaNode::Object(_)) {
        return Err(());
    }
    Ok(schema)
}

fn compile_node(value: &Value, depth: usize, remaining: &mut usize) -> Result<SchemaNode, ()> {
    if depth > MAX_AGENT_RESPONSE_SCHEMA_DEPTH || *remaining == 0 {
        return Err(());
    }
    *remaining -= 1;
    let object = value.as_object().ok_or(())?;
    match object.get("type").and_then(Value::as_str).ok_or(())? {
        "object" => compile_object(object, depth, remaining),
        "array" => {
            exact_keys(object, &["type", "items"])?;
            let item = compile_node(&object["items"], depth + 1, remaining)?;
            Ok(SchemaNode::Array(Box::new(item)))
        }
        "string" => scalar(object, SchemaNode::String),
        "boolean" => scalar(object, SchemaNode::Boolean),
        "null" => scalar(object, SchemaNode::Null),
        "number" => scalar(object, SchemaNode::Number),
        _ => Err(()),
    }
}

fn compile_object(
    object: &Map<String, Value>,
    depth: usize,
    remaining: &mut usize,
) -> Result<SchemaNode, ()> {
    exact_keys(
        object,
        &["type", "properties", "required", "additionalProperties"],
    )?;
    if object["additionalProperties"] != Value::Bool(false) {
        return Err(());
    }
    let properties = object["properties"].as_object().ok_or(())?;
    let required = object["required"].as_array().ok_or(())?;
    validate_required(properties, required)?;
    let mut children = BTreeMap::new();
    for (name, schema) in properties {
        let child = compile_node(schema, depth + 1, remaining)?;
        children.insert(name.clone(), child);
    }
    Ok(SchemaNode::Object(children))
}

fn validate_required(properties: &Map<String, Value>, required: &[Value]) -> Result<(), ()> {
    if properties.len() > MAX_AGENT_RESPONSE_OBJECT_FIELDS || required.len() != properties.len() {
        return Err(());
    }
    let names = required
        .iter()
        .map(Value::as_str)
        .collect::<Option<BTreeSet<_>>>()
        .ok_or(())?;
    if names.len() != required.len() || !properties.keys().all(|name| names.contains(name.as_str()))
    {
        return Err(());
    }
    Ok(())
}

fn exact_keys(object: &Map<String, Value>, names: &[&str]) -> Result<(), ()> {
    if object.len() != names.len() || !names.iter().all(|name| object.contains_key(*name)) {
        return Err(());
    }
    Ok(())
}

fn scalar(object: &Map<String, Value>, node: SchemaNode) -> Result<SchemaNode, ()> {
    exact_keys(object, &["type"])?;
    Ok(node)
}

impl SchemaNode {
    pub(super) fn accepts(&self, value: &Value) -> bool {
        match self {
            Self::Object(properties) => value.as_object().is_some_and(|object| {
                object.len() == properties.len()
                    && properties.iter().all(|(name, shape)| {
                        object.get(name).is_some_and(|value| shape.accepts(value))
                    })
            }),
            Self::Array(item) => value
                .as_array()
                .is_some_and(|array| array.iter().all(|value| item.accepts(value))),
            Self::String => value.is_string(),
            Self::Boolean => value.is_boolean(),
            Self::Null => value.is_null(),
            Self::Number => value.is_number(),
        }
    }
}
