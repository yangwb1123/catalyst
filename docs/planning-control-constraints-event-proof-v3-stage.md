# Planning control constraints: event consumer proof v3 — staged design

This repository-only preview carries replayed HTTP-to-event declaration paths
into planning as evidence still owed. It adds `obligations.event_consumer_proof`
to v3; v1 and v2 remain separate, unchanged wire versions.

## Build and replay

`planningconstraints.BuildV3` takes typed inputs through the same v2 planning
and assessment boundary. The optional event selection supplies the original
publish-association and native event inputs, not a caller-authored bridge
report. The builder derives the HTTP operation, route binding and opaque
index from the selected planning prescan, rebuilds the native bridge, and
checks that its HTTP artifact identifies the same prescan. It binds the
event evidence to the planning change and its exact project/run and
envelope, manifest and snapshot digests.

Without an event selection, the obligation reads `not_selected`, with no
bridge digest pair, consumer rows or additional evidence requirements. That
is not evidence that the change lacks event dependencies. For a selected
bridge, `artifact_sha256` identifies the complete canonical bridge bytes;
`report_sha256` retains the separate bridge seal. Both are distinct from
the v3 report seal.

A joined native path contributes a row only when it ends at a declared
receive endpoint. Send endpoints, including intermediate declared send
hops, do not constitute consumer evidence. Each row retains the literal
declared role, endpoint, node ID, and the native event suffix edge IDs and
distance. A selected scope with no receive rows records
`no_declared_receive_target_observed`, even if a cross-surface link exists. Roles
here are names in declared event bindings, not identities or review assignments.

## Evidence still required

Any selected bridge leaves actual consumer identity, delivery observation,
idempotency, observability, ordering, outbox behavior, registry binding,
replay and schema compatibility as required evidence. Each receive row's
status is `unknown`; the top-level event-support status is also `unknown`,
and actual consumers and delivery remain `not_observed`. No declaration,
missing path or empty selection determines runtime impact.

These are advisory evidence requirements. They do not change materiality
or workflow floors, reviewers, approval rules, engineering gates or
lifecycle topology. The report remains ineligible for G3 and not execution
ready. It neither performs an Assessment Join nor authorizes, installs,
routes, delivers, or executes anything. There is no new CLI or Registry wiring.

## Validation

The [v3 schema](contracts/planning-control-constraints-preview-v3.schema.json)
checks decoded shape and fixed boundaries. Its local references preserve
the frozen policy constraints and native endpoint vocabulary. Resolve
these schema resources offline under their canonical IDs. Shape validation
does not prove an endpoint is the terminal node of a particular path, match
distance to edge count, establish canonical ordering, or verify capture
and artifact digests. `planningconstraints.ReplayV3` reconstructs the report
from the original typed inputs, then compares every canonical byte; the
expected report does not seed the build.

The `report_sha256` seal hashes the UTF-8 domain
`forgeos.governance.planning-control-constraints-preview.v3`, one NUL, and
the canonical report with only `report_sha256` set to `""`.

The [union input fixture](contracts/fixtures/planning-control-constraints-event-proof-v3.json)
puts the existing synthetic planning and event declarations in one strict
capture. The [expected v3 report](contracts/fixtures/planning-control-constraints-event-proof-v3-expected.json)
was assembled independently from the rebuilt native v2 constraints and native
bridge, without using `BuildV3`. A cold replay compares every byte with Git
unavailable. The two declared receive targets in this fixture do not prove
that either application is an actual consumer.
