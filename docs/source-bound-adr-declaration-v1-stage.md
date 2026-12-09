# Source-bound ADR declaration v1 — staged design

This repository-only Go projection advances the ADR part of the Wave 2
deterministic extractor. It records one proposed document, not a project-wide
ADR inventory, an owner graph, or a decision about impact or authority.

## Exact source binding

The caller passes the complete compact
[ADR-0070 production](adr/ADR-0070-local-project-source-snapshot-v1.md), one
explicit repository-relative path, and the complete raw Markdown preimage to
the internal `adrdeclarationlexical.Project` function. A strict decoder
validates the capture. The selected path must exactly match an included
regular entry, and both the raw byte count and SHA-256 must match it. The
projection does not normalize or open that path, discover files, run Git,
or access the network.

The existing [ADR-0067 validator](adr/0067-proposed-only-adr-v2-frontmatter.md)
then checks the exact Markdown and the basename of the selected path. It
validates the full proposed-only framing, identity, reference shape and
order, body, and source digests. It does not choose a path from the
document's frontmatter. Legacy Markdown has no fallback parser here;
neither a legacy status label nor an accepted-looking v2 document can pass
as a proposal. This does not change the
[unverified legacy read import](adr/ADR-0087-legacy-governance-read-import-governance-and-source-distribution.md).

## Declaration and evidence

Project and run identities come only from the supplied capture. The output
keeps the capture envelope, snapshot, manifest, path and entry digests
separate from the raw Markdown content digest and from the ADR's body and
self digests. The declaration carries the ADR ID, document name, `proposed`
status, and authored owner, approver, scope, implementation, context,
driver, assumption, evidence, affected-node and supersedes references.
Empty lists record that the selected document declared none in that field;
they do not establish absence in the project.

References are strings, never resolved subjects, files, facts, or graph
edges. The wire reports `adr_coverage: partial`,
`reference_resolution_status: not_performed`, `freshness_status: unknown`,
and `system_knowledge_status: unknown`. It keeps `atomic` and
`authority_attested` false. Matching digests do not authenticate the capture
or the author and do not attest approval, acceptance, currentness,
compliance, implementation, or authority.

## Wire and replay

The [closed v1 schema](contracts/source-bound-adr-declaration-v1.schema.json)
covers decoded wire shape. The wire is compact canonical UTF-8 JSON with
lexically sorted keys, no trailing LF, and a 512 KiB ceiling. Its seal is
lowercase SHA-256 of the literal UTF-8 domain
`forgeos.governance.source-bound-adr-declaration.v1`,
one NUL byte, and the canonical report with only `declaration_sha256`
replaced by the empty string. The other digests keep their original
preimages and domains.

`adrdeclarationlexical.Replay` requires the original capture, selected path,
raw ADR, and exact expected report bytes. It reconstructs the report and
compares the result byte for byte. A schema-valid or self-sealed report is
not a substitute for replay. The
[frozen replay fixture](contracts/fixtures/source-bound-adr-declaration-v1.json)
uses the existing ADR-9001 proposal and a deterministic synthetic capture.
Run its exact-byte replay tests with
`go -C forge-core test ./internal/adrdeclarationlexical`.

This slice adds no command, registry entry, scaffold, installed capability,
index or graph integration, authorization, persistence, or runtime behavior.
It leaves broader Wave 2 extraction and coverage open.
