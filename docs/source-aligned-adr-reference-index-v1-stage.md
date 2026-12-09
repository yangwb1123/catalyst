# Source-aligned ADR reference index v1 — staged design

This repository-only Go index answers one question: which explicitly selected
Proposed ADR documents declare a given literal token in a given reference
family? The `internal/adrreferenceindex` package depends one-way on the opaque
v2 source index. It reads only the evidence anchors from locally derived v2
bytes and rebinds them to the exact capture. It does not change the base
package's exports or the v1/v2, release/event, and HTTP/event wires.

## Build, query and rebuild

`BuildADRReferenceIndex` consumes the exact original `ExtendedRequest` and
zero to sixteen explicitly selected ADR path/raw Markdown pairs. The v2
base derivation still requires its Go, SQLite, event and HTTP preimages.
Each ADR must be a regular entry in the very same strict ADR-0070 capture,
and is independently validated by the source-bound Proposed ADR projector.
Duplicate paths and duplicate ADR identities fail closed. No selector is
resolved as a file, and no unselected document is discovered. Selected raw
bytes total at most 2 MiB, and at most 4,096 reference occurrences are admitted.

Documents are sorted by exact path; rows are sorted by exact `(family,
token)` and contain sorted declaring paths. `Lookup` returns detached source
receipts and the originating capture identity. Identical tokens in distinct
families remain distinct. `no_match_in_selected_documents` does not mean
absence from a repository or no impact. Coverage is `partial` when any ADR is
selected and `not_observed` for an empty selection; freshness and system
knowledge remain `unknown` in both cases.

`RefreshADRReferenceIndex` may reuse proven v2 native facts from an opaque
same-project baseline. Every ADR is revalidated against the new capture,
even if its bytes did not change, and old ADR receipts are never copied into
the new generation. Supplying stale preimages is an error; an intentional
selection change can produce fewer rows. A digest or declared run change is
not proof of age or chronological order. Failed refresh publishes no output.

`CompareADRReferencePreimages` separately compares earlier selected paths
to the supplied later capture. Changed bytes or a path that is not visible
request investigation and retire the old evidence for that comparison;
neither means that a file was deleted. Matching bytes do not rebind any old
receipt. This comparison is not included in the sealed v1 index artifact.

## Evidence and boundaries

The [closed schema](contracts/source-aligned-adr-reference-index-v1.schema.json)
checks only output shape. The canonical wire binds the raw v2 artifact hash
and its own seal, capture envelope/snapshot/manifest hashes, and each native
ADR artifact hash, native seal, raw source, entry, path and v2 body/self
digests. The index seal hashes the domain `forgeos.governance.source-aligned-adr-reference-index.v1`,
one NUL and compact canonical JSON with only `index_sha256` set to `""`.
`ReplayADRReferenceIndex` rebuilds both layers from original inputs with no
reuse seed, then compares exact bytes. Output shape or a self-seal alone is
not evidence of reconstruction.

The [frozen replay fixture](contracts/fixtures/source-aligned-adr-reference-index-v1.json)
adds one exact Proposed ADR to the existing synthetic v2 corpus. Its expected
sidecar is computed independently of the sidecar implementation. Tests replay
it from a private working directory with no Git on `PATH`. Separate tests
exercise real captures, typed reference collisions, and drift across captures.

Rows point from typed authored tokens to declaring document receipts. They
do not resolve references to owners, approvals, ADR lifecycle decisions,
files, claims, graph nodes, evidence, or authority. No v44 owner-graph
dependency, ambient path discovery, persistence, routing, installer, CLI,
runtime action, or impact closure is supplied by this slice.
