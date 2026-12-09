# Source-bound API and event declarations — staged design

This slice advances the Wave 2 API/event schema extraction requirement. It is
not a shipped protocol, full standard validator, installed graph profile,
producer, consumer registry, or completed impact analysis.

## Repository command

From the Catalyst repository root, supply the output of a separate ADR-0070
project capture and the exact raw JSON file recorded in it:

```sh
go -C forge-core run ./cmd/forge-api-event-declarations \
  --profile closed-fixed-event-envelope-json-schema-2020-12 \
  --path docs/contracts/forge-prompt-accepted-audit-v1.schema.json \
  --capture-file /absolute/path/to/project-capture.json \
  --source-file /absolute/path/to/forge-prompt-accepted-audit-v1.schema.json
```

The command is repository-only: it does not add a `forge` subcommand,
install an adapter, discover a capture, or open `--path`. Both file arguments
are explicit physical inputs, interpreted relative to the command's working
directory. The command reads bounded regular files, not stdin or URLs;
this is not filesystem isolation. Capture input accepts only canonical
bytes, optionally followed by the one LF of `forge project-snapshot capture`.
Source input is never trimmed or reserialized. Success writes one canonical
declaration object followed by one LF. Usage and input errors do not emit a
declaration on stdout.

For the synthetic HTTP fixture, select
`openapi-3.1.0-json-local-payload-declarations` and its exact captured path and
raw fixture file instead. Neither profile observes freshness, deployment,
consumers, or runtime behavior.

## Binding and byte evidence

The caller selects one profile and one exact repository-relative JSON path,
and supplies the complete canonical ADR-0070 production plus that file's
complete raw bytes. The extractor never opens the selected path. It requires
an included regular file entry with the same exact path, byte count and raw
SHA-256, and derives project and run solely from the capture. A valid-looking
contract from another path or with different preimage bytes cannot substitute.
The output carries the ADR-0070 envelope, snapshot, manifest, path and entry
digests separately from the raw source digest.

The bounded UTF-8 parser accepts one object, rejects duplicate decoded member
names (including escaped aliases) and retains token and value offsets before
normalization. Byte ranges are zero-based half-open in the complete original
source. The profile rejects control and bidi scalars, ambiguous replacements
such as unpaired surrogate escapes, and input/shape limit violations. JSON
source need not be compact or sorted; after binding, its original whitespace
and escapes are part of exact evidence.

## Closed event-envelope declarations

The first profile selects a root [JSON Schema Draft 2020-12
declaration](https://json-schema.org/draft/2020-12/json-schema-validation) with
a direct closed object, a bounded explicit URI token, and direct property
objects. It preserves exact fixed `event_type`, `schema_id` and positive
`schema_version` declarations. The string discriminators must agree; each is
an unambiguous solitary `const`. Identity/discriminator keys must be required.
Every admitted property is returned with its property-schema range and exact
member in `required` (or no such range); the nested schema body is opaque.
Reject unsupported root combinators, reference-based or dynamic discriminators,
duplicate requirements, and missing property definitions.

The real repository source is `docs/contracts/forge-prompt-accepted-audit-v1.schema.json`,
which declares `forge.prompt.accepted.v1`, version 1, and 18 required fields.
Nested validators, URI resolution and instance data are not evaluated. This
does not establish publisher, broker, delivery, replay, consumer, outbox, or
ordering behavior, nor does it assert that a particular event was produced.

## HTTP payload declarations

The second profile admits a narrow [OpenAPI
3.1.0](https://spec.openapis.org/oas/v3.1.0.html) JSON subset: explicitly
bounded info, concrete paths, supported lowercase methods, globally unique
case-sensitive operation IDs and exact response codes. Request and response
payloads, when present, must be declared directly as `application/json`
using one same-document `#/components/schemas/<name>` reference and an
existing selected literal component. The exact ref and component source
ranges are retained. Absent response content yields no schema, rather than
inventing an empty-body schema. External, non-direct, and unknown references
reject without any network or file read. Nested shapes remain opaque;
resource-scope and reference keywords within those component shapes are not
admitted by this subset.

The explicit `openapi-taskd-contract-source.json` fixture is a **synthetic
proposed** HTTP contract for representative task operations. It does not
establish any route, build selection, mounted API, deployed schema, client
consumption, successful validation, or compatible behavior.

## Frozen replay and limits

`source-bound-api-event-declarations-v1.json` embeds a separate synthetic
capture, both selected source preimages, and both expected contract artifacts.
Replay rebuilds from complete original inputs, then compares exact supplied
output bytes without parsing them as authority. The wire uses compact
canonical JSON, a literal NUL-suffixed digest domain
`forgeos.governance.source-bound-api-event-declarations.v1` and a SHA-256
self-seal with only `declarations_sha256` empty. Each result includes one
contract family and null for the other. `api_event_coverage` is `partial`;
system knowledge and freshness remain `unknown`; consumer/transport are
`not_observed`; schema evaluation is `not_performed`; `atomic` is false.
The output shape schema can validate syntax and vocabulary, not byte ranges,
digests, evidence binding, or actual contract evaluation.

No source-aligned attachment composition, AsyncAPI, Proto, generated
OpenAPI, compatibility verdict, application-consumer registry, delivery
behavior, or §11 A/B completion is claimed by this slice.
