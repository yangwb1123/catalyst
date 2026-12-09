# Source-aligned observation overlay drift v1 — staged design

This repository-only Go report compares sources already consumed by a release
and event observation overlay with the visible paths in another caller-supplied
ADR-0070 capture. It is an investigation aid: it does not measure the age of an
artifact, observe external state, or determine the effect of a source change.

## Evidence and scope

`overlaydrift.Build` takes the original v2 index inputs and the release/event
overlay's original native input bytes with a second capture. The report binds
both baseline artifacts by complete wire hash and original domain seal, and
records the baseline and comparison capture envelopes, manifests, snapshots,
and declared project and run IDs. The two captures must declare the same
project. Their run IDs need not match and do not establish chronological order.

Rows refer only to the exact paths and source roles previously selected by the
overlay: release workflow, AsyncAPI declaration, or explicit event-topology
descriptor. The comparison uses exact regular entries and recorded metadata
from the supplied capture. It does not reopen paths, consume comparison file
bytes, parse new source versions, discover renamed paths, or produce a new
overlay. Rows are ordered by attachment profile, baseline path, and witness
profile. `missing_witness_profiles` lists the sorted source roles without a
baseline witness: AsyncAPI declarations, explicit event-topology descriptor,
and release workflow. Unselected roles and roles without an admitted witness
are not observed, not absent. This list is independent of paths that were
observed in the baseline but are not visible in the comparison.

| Comparison at the same path | Row status | Investigation | Retire earlier evidence for this comparison |
| --- | --- | --- | --- |
| No exact regular entry observed | `not_visible` | Required | Yes |
| Byte count or content digest differs | `bytes_changed` | Required | Yes |
| Bytes match; entry metadata digest differs | `bytes_match` | Required | No |
| Bytes and entry metadata digest match | `bytes_match` | Not indicated by this row | No |

Retirement is scoped to citing earlier evidence against the comparison capture;
the original evidence remains tied to its own capture. A null comparison
witness does not assert deletion or explain why a path was not visible. A
matching row does not rebind earlier evidence, prove inventory parity, or
justify a no-impact finding. The report as a whole always requests
investigation and keeps freshness, impact, and system knowledge `unknown`.

## Canonical replay

The [closed schema](contracts/source-aligned-observation-overlay-drift-v1.schema.json)
describes decoded shape, including the mutually exclusive row states. It cannot
prove path or digest equality across records, evidence uniqueness and ordering,
or admission in a capture. `overlaydrift.Replay` cold-builds the base index and
overlay from their original inputs, derives the comparison, and checks every
canonical report byte. The expected bytes do not seed construction.

The report seal is SHA-256 over the UTF-8 domain
`forgeos.governance.source-aligned-observation-overlay-drift.v1`, one NUL, and
the canonical UTF-8 report with only `report_sha256` replaced by `""`. Artifact
hashes in the report are over complete original wire bytes; their seals keep
their own original domains.

Neither a well-shaped report nor a successful replay grants authority or proves
runtime behavior, deployment, ownership, freshness, or impact closure. This
slice does not consume v44 owner-graph records, mutate Registry, route work,
persist artifacts, or change the existing base and overlay wires.

The [frozen fixture](contracts/fixtures/source-aligned-observation-overlay-drift-v1.json)
independently prescribes a changed registry, an original AsyncAPI path no
longer visible despite matching bytes elsewhere, and unchanged release bytes.
It replays with no Git on `PATH`. Separate tests exercise real captures,
including a metadata-only change and omitted witness roles.
