# Source-aligned partial observation index v2 — staged refresh design

This scratch implementation advances Wave 2 source coverage, staleness and
incremental rebuilding. It does not replace a frozen v1 wire, install a
registry capability, flatten a GraphSnapshot, or close impact scenario A/B.

## Inputs, exact reproduction and v2 shape

`BuildExtended` derives four native artifacts against one strict ADR-0070
capture: Go lexical HTTP/ADR-0066 composition, SQLite migration declarations,
closed event envelope declarations, and OpenAPI payload declarations. Every
actually consumed file (including Go module and diagnostic inputs) must be an
exact included regular capture entry by canonical path, size and raw digest.
The selected contributor paths are disjoint. Go also supplies its complete
native ADR-0053 production; its declared run must equal the source spine's.

The v2 index retains native artifact and upstream digests in that exact
attachment order. It compares the named Go input selection and regular nested
module markers against the Go lexical plan of visible regular ADR-0070 entries.
A contradiction or unreadable selected Go file rejects cold build and refresh
before any cached Go evidence can be used. This is not complete inventory
parity: excluded and ignored paths, nonregular lexical boundaries, and actual
capture intervals are not fully reconstructable from this comparison.

The version is `forgeos.governance.source-aligned-partial-observation-index/v2`.
Crosswalk entries are sorted by raw path. The self-seal hashes the canonical
complete v2 index, with only `index_sha256` empty, after the domain
`forgeos.governance.source-aligned-partial-observation-index.v2` and one NUL.
`ReplayExtended` independently cold-builds from the original inputs and
requires byte equality. The expected index is never interpreted as input.
The earlier two-contributor v1 wire and proof corpus are unchanged.

## Incremental rules

`RefreshExtended` validates the entire new source binding before considering
any reuse. Prior state is an opaque Go value created by a successful build or
refresh; canonical output bytes alone cannot create a cache. A change of
declared project when refreshing with a prior state rejects. The build
constructs into new state and returns no result on partially invalid inputs.

- Go may reuse its native output only with an exact same native production
  seal and ordered selected file paths and bytes. New crosswalk and source
  bindings still come from the new snapshot. Replaying another declared run
  requires that run's native Go production.
- SQLite may reuse only parsed declaration facts with the same exact raw
  source, path, and constant identifier. The new envelope is always bound,
  and the native artifact and seal are produced for that envelope.
- Event and HTTP may reuse only each profile's own parsed facts for the
  same exact raw source and path. That profile's new envelope and artifact
  seal are produced on both a hit and a miss.

Reuse flags measure the implementation path and remain outside canonical
wire bytes. A deliberate HTTP-only edit allows native Go output to remain
exact, and SQLite/event syntax facts to be reused; their new native seals
still bind the refreshed source capture. Independently rematerializing all
four artifacts must produce the same complete v2 index bytes.

## Drift, scope and unknowns

`ComparePreimages` compares an opaque old index with one selected same-project
ADR-0070 capture without treating that capture as authoritative chronological
order. Each formerly consumed path is `bytes_match`, `bytes_changed`, or
`not_visible`. Changed/unavailable preimages are not valid for the compared
snapshot and require investigation; they retain only their historical
meaning. Matching bytes with changed entry metadata are distinguished.
The report separately flags changed or unresolved visible Go selection, even
when every previously consumed path still matches. A matching visible
selection does not attest bytes, inventory completeness, or freshness.

`BuildDriftReport` canonically seals that comparison with the baseline v2
index seal and both capture envelope digests. It uses
`forgeos.governance.source-preimage-drift-report/v1`, a separate NUL-suffixed
digest domain `forgeos.governance.source-preimage-drift-report.v1`, and
`report_sha256` as the only emptied field. `ReplayDriftReport` rebuilds the
comparison from the opaque baseline and explicit capture before requiring
output equality; recomputing an edited report's hash cannot legitimize it.

No dependence is inferred from names, timestamp, Git HEAD, shared project
label, or same-source byte agreement. Cross-surface dependency and system
knowledge remain unknown, inventory parity is not evaluated, and capture
atomicity is false. This remains a partially observed source index; it does
not mount an HTTP route, run SQLite, assert consumers, or compute impact.
