use serde::{Deserialize, Serialize};

use crate::{ConversationOwner, OwnedRunSummary, PendingRunIntent, PendingRunIntentCursor};

pub const MAX_LOCAL_INTENT_PAGE_LIMIT: usize = 25;

/// Local operator selection, matched against the exact stored owner and Project.
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct LocalIntentSelection {
    pub owner: ConversationOwner,
    pub project_id: String,
    pub intent_id: String,
}

#[derive(Clone, Debug, Eq, PartialEq)]
pub struct LocalIntentPageRequest {
    pub owner: ConversationOwner,
    pub project_id: String,
    pub before: Option<PendingRunIntentCursor>,
    pub limit: usize,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LocalIntentPreparation {
    Unprepared,
    Prepared,
    Cancelled,
}

/// Bounded observation; nonterminal does not assert that a worker is running.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalIntentSummary {
    pub admission: PendingRunIntent,
    pub preparation: LocalIntentPreparation,
    pub run: Option<OwnedRunSummary>,
    pub prepared_at_ms: Option<u64>,
    pub cancelled_at_ms: Option<u64>,
}

/// Historical diagnosis from one snapshot, never permission to execute or resume.
#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LocalIntentDiagnosis {
    Unprepared,
    Cancelled,
    SeedOnly,
    RecoveryRequired,
    PendingToolEffect,
    Terminal,
}

/// Metadata from the source observation and, when bound, its full Run journal.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalIntentExplanation {
    pub intent: LocalIntentSummary,
    pub diagnosis: LocalIntentDiagnosis,
    pub journal_inspected: bool,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalIntentPage {
    pub project_id: String,
    pub intents: Vec<LocalIntentSummary>,
    pub next_cursor: Option<PendingRunIntentCursor>,
    pub has_more: bool,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LocalIntentCancellationDisposition {
    Cancelled,
    Replayed,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalIntentCancellation {
    pub intent_id: String,
    pub run_id: Option<String>,
    pub cancelled_at_ms: u64,
    pub disposition: LocalIntentCancellationDisposition,
}
