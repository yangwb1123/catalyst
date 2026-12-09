# Source-aligned partial observation index — staged design

This is an implementation experiment for the adopted Wave 2 source and
coverage requirements. It is not an ADR, Registry entry, full GraphSnapshot,
change impact report, or accepted product mode.

## Exact input

Supply one complete canonical ADR-0070 project source production, one complete
canonical ADR-0053 Go dependency production and its ordered complete selected
regular Go/go.mod byte inputs, plus the selected SQLite Rust path, constant and
exact source bytes. Supply the complete expected native Go HTTP composed view
and SQLite lexical declaration view. Project and run come from ADR-0070; the
Go producer must declare that run. Same project or run alone is not evidence
of equal repository identity or capture intervals.

Each consumed input must match an exact included regular ADR-0070 entry by
raw path, size, and raw SHA-256. Do not substitute a matching digest at another
path. The Go profile replay independently requires all selected preimages,
including diagnostic files, and rederives the unchanged embedded ADR-0066
view from the original ADR-0053 input. SQLite replay accepts only the same
complete ADR-0070 bytes, not another envelope with apparently similar fields.
There is no input fallback, environment discovery, path open, SQLite
execution, or real-time evaluation.

## Canonical index

`forgeos.governance.source-aligned-partial-observation-index/v1` is compact
canonical UTF-8 JSON. Attachment rows are in Go HTTP, then SQLite order.
Their `artifact_sha256` is the raw SHA-256 of each entire exact native view;
`upstream_sha256` binds either the ADR-0053 production seal or the ADR-0070
envelope seal according to that attachment's profile. These are not shared
digest domains. Native graph IDs, local node/range evidence, and coverage stay
inside their respective outputs. The index does not count them as one graph.

The exact consumed preimage crosswalk is sorted by raw repository-relative
path. Each row binds the corresponding native profile, the ADR-0070 entry and
path digests, and the raw size/content digest. Entry and path IDs always retain
ADR-0070 meanings. The top-level `index_sha256` binds the whole canonical
index with only that field empty, using
`forgeos.governance.source-aligned-partial-observation-index.v1` plus one NUL.
Index replay reproduces all joins and both artifacts, then compares expected
bytes without interpreting the supplied expected index.

## Falsifiers and epistemic boundary

Force the same declared run and Git revision but change one consumed preimage
without changing its size; reject. Reject extra, missing, aliased, reordered,
or nonregular inputs and replaced native outputs. Do not reuse previously
frozen independent fixtures as a common capture. Build the test inputs in one
explicit synthetic repository with preserved Go and Rust paths.

If a spine contains an additional eligible Go file not in the go capture,
input alignment may still hold. Matching consumed files cannot imply equal
inventory/selection or complete project coverage; `inventory_parity` remains
`not_evaluated`. Do not infer API-to-DB or owner relations, even when names,
project declaration and source revision agree. `cross_surface_dependencies`,
`system_knowledge_status`, and `freshness_status` stay `unknown`;
`atomic` is false. No §11 scenario, safety decision, or authority is
established here.
