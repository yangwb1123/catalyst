# Source-bound release-workflow declarations — staged design

This closed profile advances the release/deployment evidence boundary of Wave
2 by extracting a **planning declaration**, not an observed deployment. It
implements no deployment, target environment, approval or installation.

Use one strict ADR-0070 capture and the exact regular preimage at
`.agent/workflows/deploy.yml`. The path, regular kind, raw size and raw
SHA-256 must agree. The profile does not discover similarly named workflows,
read a path, evaluate YAML generically, interpret prose as instructions, or
invoke external commands. The bounded grammar accepts the specific document
layout and supported literal declarations; unknown or ambiguous control
structure rejects instead of disappearing into a partial success.

The extractor preserves the declared read-only `release-planning` and
`release-plan-validation` phases, all five literal `docs/release/` output
paths, and the exact external-evidence human gate, loopback and handoff
declarations. Every interpreted literal has an unadjusted zero-based
half-open byte range into the original YAML. Comments and restricted prose
are not converted into executable semantics.

[ADR-0005](adr/0005-declarative-production-delivery-boundary.md) leaves actual
application to external CI/operator. The projection therefore distinguishes
partial release-workflow declaration coverage from deployment/environment
coverage `not_observed`. External application, approval, deployment and
output-file existence remain `not_observed`; freshness and system knowledge
remain unknown, and `atomic` is false. A declared output/binding name cannot
establish that any artifact was materialized.

The wire API is
`forgeos.governance.source-bound-release-workflow-declarations/v1`.
Its domain SHA-256 covers the complete compact canonical JSON with only
`declarations_sha256` empty, prefixed by
`forgeos.governance.source-bound-release-workflow-declarations.v1` and one
NUL. Exact replay rederives from the same raw source and entire capture,
never allowing the expected wire to supply a truth or approval fact.

The frozen `source-bound-release-workflow-declarations-v1.json` sample
contains a synthetic capture of the exact checked-in workflow bytes; it
does not represent a current observation. A CI or rollback workflow, file
alias, disappearance or changed preimage cannot stand in for this profile.
This is not registered, distributed, or sufficient to close deployment or
impact-system coverage.
