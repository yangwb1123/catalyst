# Source-bound data lifecycle preview v1 — staged design

This repository-only preview establishes a data evidence lane for Wave 2 §11 A.
It compares deletion approaches for an explicitly selected asset. It neither
chooses an approach nor runs a database operation. The employee account source
used for the scenario is synthetic, not a deployed employee system.

## Captured declaration and SQLite evidence

The [declaration schema](contracts/declared-data-lifecycle-v1.schema.json) describes
one compact canonical JSON object. Its exact bytes must match a regular `.json`
entry at the selected literal path in a strict ADR-0070 project capture. The
object gives an asset label, one Rust migration path and named constant, the
exact selected table spelling, and a list of column classifications. Column
names are strictly sorted by raw spelling and unique; an empty list is not a
finding that the asset contains no personal data.

The lexical SQLite producer consumes the exact selected Rust source bytes and
rebuilds the native declaration report from that same capture. Only supported
declarations in the selected literal can bind a table or column. Quoted decoys,
unsupported or unselected declarations, and missing evidence do not establish
database facts. A schema-valid declaration supplies neither the captured source
bytes nor the native report. Capture witnesses bind provenance, not deployed
schema, migration execution, legal status, or runtime semantics.

Classifications belong to authored declarations. A name such as `work_email`, a
declared SQL type, or an exact byte range does not establish that actual personal
data is present or absent. The preview does not inspect or expose database rows.

## Alternatives and review evidence

- **Hard delete:** investigate constraints and cascades, downstream copies,
  retention and holds, and evidence of backup/restore boundaries. A source
  declaration is not proof of irreversibility, blast radius, or actual erasure.
- **Soft delete:** investigate query filtering, uniqueness and re-use, access to
  retained data, audit and restore behavior, and any later purge. Marking a row
  inactive is not proof that personal data has been removed.
- **Anonymize and retain:** investigate which identifiers and copies remain,
  re-identification risk, audit minimization, retention criteria, and what can
  or cannot be restored. An anonymization claim does not establish its effect.

Data, Security, QA and Release are evidence review lanes, not reviewer
assignments or satisfied gates. Data examines schema, migration and query
behavior; Security examines classification, authorization, audit and retention;
QA asks for selected assertions and execution results; Release asks for a
rehearsal and recovery evidence. None is inferred from capture membership alone.

## Scope and replay

Cold replay rebuilds from the original capture and selected source bytes. The
expected result cannot supply evidence or select an alternative. The [closed
output schema](contracts/source-bound-data-lifecycle-preview-v1.schema.json)
distinguishes no migration selection from `asset_not_selected`,
`selected_table_not_observed`, and `declared_table_observed`. A witnessed
migration source without a selected asset does not pick a table. A missing
selected table does not establish its absence. Shape validation alone does not
establish canonical bytes, capture membership, classification-to-column
correspondence, or exact replay.

The [synthetic employee input fixture](contracts/fixtures/data-lifecycle-employee-synthetic/fixture.json)
and its [expected preview](contracts/fixtures/data-lifecycle-employee-synthetic/expected-preview.json)
freeze the comparison. An independent Python oracle produced the expected
bytes from the native SQLite lexical report without calling the preview
builder. The regression test cold-replays those bytes without Git.

Actual employee data, UI/backend behavior, HTTP routes, RBAC, audit, retention,
query filtering, migration and recovery are not established by this slice.
Missing evidence remains unknown. This does not close §11 A, change existing
planning floors or permissions, install an adapter, or mutate Registry.
