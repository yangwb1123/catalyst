use super::Status;
use serde::de::{Deserializer, MapAccess, Visitor, value::MapAccessDeserializer};
use serde::{Deserialize, Serialize};
use serde_json::json;

// Mirror the exact wire shape of harness/acceptance.mjs --json. Policy (including
// production NO_TOOL handling) belongs to the live gate, not to the Agent.
const REQUIRED: [&str; 6] = [
    "test_pass",
    "app_test_pass",
    "complexity_violations",
    "arch_violations",
    "architecture",
    "security_findings",
];
const OPTIONAL: [&str; 5] = [
    "dependency_vulnerabilities",
    "lint",
    "coverage",
    "typecheck",
    "build",
];

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct Row {
    criterion: String,
    status: String,
    category: String,
    // Detail may contain source, terminal controls, credentials or local paths.
    #[serde(rename = "detail", skip_serializing)]
    _detail: String,
}

impl Row {
    fn valid(&self) -> bool {
        matches!(
            (self.status.as_str(), self.category.as_str()),
            ("PASS" | "FAIL", "applicable") | ("N-A", "no_tool" | "inapplicable")
        )
    }
}

// Derived structs also accept positional arrays. Require a JSON object and
// retain serde's duplicate-key checks by reading the original map directly.
struct ObjectRow(Row);

impl<'de> Deserialize<'de> for ObjectRow {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct ObjectVisitor;
        impl<'de> Visitor<'de> for ObjectVisitor {
            type Value = ObjectRow;

            fn expecting(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                f.write_str("a criterion object")
            }

            fn visit_map<M: MapAccess<'de>>(self, map: M) -> Result<Self::Value, M::Error> {
                Row::deserialize(MapAccessDeserializer::new(map)).map(ObjectRow)
            }
        }
        deserializer.deserialize_map(ObjectVisitor)
    }
}

pub(super) struct Report {
    pub status: Status,
    pub candidate_sha256: Option<String>,
    code: Option<i32>,
    reason: Option<&'static str>,
    criteria: Vec<Row>,
}

impl Report {
    pub fn unavailable(status: Status, reason: &'static str) -> Self {
        Self {
            status,
            candidate_sha256: None,
            code: None,
            reason: Some(reason),
            criteria: vec![],
        }
    }

    pub fn invalidate(&mut self, status: Status, reason: &'static str) {
        self.status = status;
        self.reason = Some(reason);
    }

    pub fn display(&self, run_id: &str, baseline: &str, json: bool) {
        if json {
            let line = json!({
                "type": "agent_acceptance",
                "run_id": run_id,
                "status": self.status,
                "reason": self.reason,
                "exit_code": self.code,
                "baseline_sha256": baseline,
                "candidate_sha256": self.candidate_sha256,
                "criteria": self.criteria,
            });
            println!("{line}");
            return;
        }
        for row in &self.criteria {
            eprintln!("  [{}] {} ({})", row.status, row.criterion, row.category);
        }
        if let Some(hash) = &self.candidate_sha256 {
            eprintln!("[acceptance] candidate sha256: {hash}");
        }
        let label = match self.status {
            Status::Passed => "passed",
            Status::Failed => "failed",
            Status::Stale => "stale",
            Status::Unknown => "unknown",
            Status::NotRun => "not run",
        };
        if let Some(reason) = self.reason {
            eprintln!("[acceptance] {label} ({reason})");
        } else {
            eprintln!("[acceptance] {label}");
        }
    }
}

fn exact_schema(rows: &[Row]) -> bool {
    rows.len() == REQUIRED.len() + OPTIONAL.len()
        && rows.iter().all(Row::valid)
        && REQUIRED
            .into_iter()
            .chain(OPTIONAL)
            .all(|name| rows.iter().filter(|r| r.criterion == name).count() == 1)
}

pub(super) fn decode(code: Option<i32>, bytes: &[u8]) -> Report {
    let rows = serde_json::from_slice::<Vec<ObjectRow>>(bytes)
        .ok()
        .map(|rows| rows.into_iter().map(|r| r.0).collect::<Vec<_>>())
        .filter(|rows| exact_schema(rows));
    let Some(criteria) = rows else {
        let mut report = Report::unavailable(Status::Unknown, "invalid_gate_output");
        report.code = code;
        return report;
    };
    let blocked = criteria.iter().any(|row| {
        row.status == "FAIL" || (REQUIRED.contains(&row.criterion.as_str()) && row.status != "PASS")
    });
    let (status, reason) = match code {
        Some(0) if !blocked => (Status::Passed, None),
        Some(0) => (Status::Unknown, Some("inconsistent_verdict")),
        Some(1) => (Status::Failed, Some("gate_rejected")),
        _ => (Status::Unknown, Some("gate_abnormal_exit")),
    };
    Report {
        status,
        code,
        reason,
        criteria,
        candidate_sha256: None,
    }
}
