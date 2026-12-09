# Source-bound DELETE/data impact v1 — staged design

This offline, repository-only slice adds a declaration path to the synthetic
employee-delete scenario in Wave 2 §11 A. It joins an exact DELETE operation
to a selected Go direct-call target and one SQLite table declaration. It does
not implement an employee deletion endpoint or execute a deletion.

The [association schema](contracts/declared-delete-data-association-v1.schema.json)
names a literal DELETE selector, the two HTTP source locators, a native Go
`calls` edge and definition range, a data asset ID and source locator, and a
Rust migration path, constant, content hash and exact table name. Select the
association's literal `.json` path and original compact canonical bytes from
one strict ADR-0070 capture. No filenames, table names or call names imply a
link on their own.

Go `Build` reconstructs the selected index, its HTTP prescan, and the data
lifecycle preview from the same capture and original selected source bytes.
The observed HTTP prefix is the explicit route binding, its implementation
step, and the selected direct call to the Go declaration. The data side
must independently bind the exact asset source and a native lexical table
with an exact name range in the selected migration. The joined relation
`declared_delete_data_use` represents the author's association, not a
database call inferred from Go or proof that the two sides run together.

The [output schema](contracts/source-bound-delete-data-impact-v1.schema.json)
distinguishes an unselected association from a selected but unmatched HTTP or
data target. Both produce `unknown` with no link. Invalid claimed source
bytes or invalid evidence produce an error. A match reports only
`declared_cross_surface_path_observed`. The report identifies the exact raw
native artifacts and their domain seals separately. `Replay` reconstructs
the report from the original inputs and compares exact bytes; schema shape
alone cannot verify capture membership or replay. Load referenced schemas
from the repository offline by their declared IDs.

The companion [data preview](source-bound-data-lifecycle-preview-v1-stage.md)
still compares hard delete, soft delete, and anonymize/retention without
choosing one. Data, Security, QA and Release remain advisory review lanes,
not assigned reviewers or satisfied approvals. The join does not prove
runtime API or UI behavior, authorization or RBAC, audit, retention, restore,
deployed schema, migration execution, query filtering, actual PII or erasure,
or test execution. Native test references are lexical only. Investigation is
required; currentness and system impact stay unknown. This does not close
§11 A or change v4 floors, permissions, or Registry.
