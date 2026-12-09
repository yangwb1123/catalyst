# Source-bound event topology prescan — staged design

This implements an evidence-bearing declaration step for Wave 2 §11 B.
It is not an installed application, broker configuration, deployed schema,
event delivery proof, or completed Order impact scenario.

## Independent application contracts

Each selected [AsyncAPI 3.0.0
document](https://www.asyncapi.com/docs/reference/specification/v3.0.0) is one
exact separately admitted regular JSON source in a common strict ADR-0070
project capture. Exact relative path, raw size and raw digest must match.
Only bounded explicit URN application IDs, literal channels and
`send`/`receive` operations of the admitted lexical profile are used.
The operation links to an exact local root channel and one message of
that same channel; the channel's message links to one exact local component.
Same-address aliases do not make another channel's message a valid ref.
No referenced file, network resource, server or transport is discovered.

The component's `application/json` payload shape is inline and opaque,
without local/external resource scopes or nested references. The projector
retains exact operation, channel, component and payload byte ranges and
hashes the entire exact payload object. It neither validates a message
against that object nor asserts schema compatibility. The immutable native
declaration wire binds the source and capture digests, project/run, and
separate execution, delivery and freshness unknowns. Distinct selected
paths cannot make a duplicated application declaration unambiguous.

## Registry and explicit sender/receiver links

The query selects an expected ordered role set and an exact sender triple:
application ID, operation ID and source path. A selected registry is
independent authored evidence of an association. It must match its exact
regular capture entry and be one closed compact canonical JSON declaration:
`forgeos.governance.explicit-event-topology/v1`, event name, exact sender,
declared transport label and role-sorted receiver endpoint declarations.
For a positive link both applications must be independently selected,
their directions must be send and receive respectively, source path and
selectors must be exact, and address, event name and raw payload digest
must agree. Neither address equality, app title, nor payload identity alone
is a registry entry. The label is not a proven common broker or environment.

An unregistered/unobserved/mismatched receiver yields UNKNOWN with no
binding. Altered captured bytes, malformed/ambiguous inputs or unsupported
native profiles reject instead of producing partial evidence. Registry
matching binds all consulted records, including the complete original
declaration; the report binds every selected document's artifact and raw
source digest, the selected registry path even when no entry is visible,
and the same project source envelope.

## Readiness and replay boundary

The lexical edge kind is `declared_event_binding`. Its scoped endpoint and
edge identities have separate canonical domains. The report API is
`forgeos.governance.source-bound-event-topology-prescan/v1`; its SHA-256
self-seal covers the compact complete report with only `report_sha256`
empty after the domain
`forgeos.governance.source-bound-event-topology-prescan.v1` and one NUL.
Replay independently rebuilds all native views and relationships; a
caller-edited and re-sealed report cannot assert new evidence.

Registry and schema can at most be partial declarations. Outbox,
idempotency, ordering, replay behavior and observability are all
`not_observed`. Actual consumers are `not_observed`, event support and
freshness are `unknown` and investigation remains required even when all
caller-selected receivers are declared. No sender or receiver was executed.

The four OrderStatusChanged application docs are explicitly synthetic.
The positive sample declares Payment and Inventory and intentionally omits
Audit from its selected registry, although the separate Audit doc describes
a valid receive operation at that exact address with the exact raw payload.
Replay preserves that distinction and does not pretend the toy paths are
real production application consumers or close scenario B.
