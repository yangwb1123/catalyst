# Source-bound HTTP contract impact prescan — staged design

The adopted Wave 2 closure requires proof-bound paths, scoped UNKNOWN on
missing or stale graph inputs, and no unproven no-impact result. This
experiment implements one such bridge and traversal. It is not a full
GraphSnapshot profile, generic ChangeImpactReport, registry capability,
compatibility verdict or §11 A/B acceptance.

## Exact common source and explicit bridge

Use an opaque successfully built four-contributor v2 source index, one
strict ADR-0070 production of the same declared project, and one exact
method/path/operation ID in the index's native HTTP contract. A capture seal
different from the index's anchor yields UNKNOWN with no paths and requires
investigation. It does not assert when source changed.

A caller may select a regular exact JSON declaration within the same source
capture. No directory or path is read, and the extractor does not discover
bindings by coincident names. The capture's exact path, size and raw digest
must match the supplied compact canonical declaration bytes. Its API is
`forgeos.governance.declared-openapi-go-association/v1` and four sorted fields:

- `api_version`
- `contract_path`: exact selected HTTP contract source
- `contract_selector`: `method`, `operation_id`, `path`
- `go_selector`: `constructor_name`, `constructor_package`, `method`, `mux_pattern`

Both selectors must agree on the exact literal method/path and must match
their **native** immutable observations. A missing binding, missing contract
operation, declaration selecting a different operation, or missing Go route
produces a specific UNKNOWN with no path. Tampered claimed bytes, malformed
declaration, invalid query or wrong project rejects; replacements cannot
steer either original observation.

The contract operation has a distinct project/path/operation-derived identity
and source range from the exact native HTTP artifact. An explicit
`declared_route_binding` records authored association evidence; it is not an
ADR-0065 edge kind, a claimed semantic equivalence, or evidence that the
Go operation complies with the HTTP contract. The Go lexical API node
identity is unchanged.

## Directed source witnesses

The prescan starts at the contract operation and follows the explicit
declaration to the associated lexical Go API node. The suffixes are exactly
the corresponding native Go paths, without their original package-to-API
prefix. They retain original edge IDs, direction, lexical relation, and
exact source ranges. The admitted suffixes are reverse `implements`, forward
route-qualified `calls`, and reverse test-role `depends_on` with a matching
native lexical test reference. Endpoint mismatch or unsupported path shapes
do not yield fabricated evidence. Paths are deterministic and bounded.

The synthetic association exercise uses the captured proposed HTTP contract
`GET /tasks` / `listTasks`, native constructor
`example/taskd/internal/httpapi.New`, native handler `collection`, and the
lexical call declarations `writeJSON` and `svc.List`. The separate test
path is `TestGetListAndItem200` (a source reference, not an observed result).
Renaming `listTasks` without updating the explicit declaration preserves
the underlying Go observation but invalidates the cross-artifact join.

## Canonical prescan status and replay

The wire uses `forgeos.governance.source-bound-http-contract-impact-prescan/v1`
and a SHA-256 self-seal over the complete canonical report with only
`report_sha256` empty, prefixed by
`forgeos.governance.source-bound-http-contract-impact-prescan.v1` and one NUL.
It binds the v2 index seal, source anchor, explicit capture, native
Go artifact digest, and exact operation/declaration traces.

The result can observe lexical paths while whole impact and freshness stay
UNKNOWN and investigation remains required. It says nothing about API
conformance, runtime routing/dispatch, test execution, consumer effects,
complete traversal, current source time, risk quantification, or authority.
`ReplayContractImpact` rederives from opaque checked inputs. No fields in
the expected report are read as input, and a substituted/re-sealed report
cannot supply new facts.
