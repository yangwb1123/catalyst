---
name: change-intake-orchestration
description: Validate one already-authored, sealed, exact canonical WorkIntent v1 declaration against the frozen structural, self-digest, and resource-bound contract. Use when Codex must check caller-supplied WorkIntent bytes without reading ambient state or claiming origin, requester, owner, references, freshness, materiality, scope, G0, routing, approval, permission, lifecycle, execution, persistence, truth, completion, or effect. Do not use to author, infer, normalize, repair, reseal, register, route, approve, persist, execute, or orchestrate work.
---

# Change Intake Orchestration

Validate one supplied sealed WorkIntent v1 declaration only. Preserve its exact bytes; this Skill does not complete change intake or orchestrate a Run.

## Validate a declaration

1. Read [references/contract.md](references/contract.md) before interpreting a result.
2. Validate the closed package from its root:

   ```bash
   python3 -I -B scripts/check_package.py
   ```

3. Supply the already-authored exact canonical JSON bytes through stdin with no arguments and no terminal LF:

   ```bash
   python3 -I -B scripts/validate_declared_work_intent.py < WORK_INTENT.exact.json
   ```

4. Accept a result only when exit status is `0`, stderr is empty, and stdout is the fixed structural marker followed by one LF. A failed output operation can leave partial or indeterminate stdout; discard stdout from every nonzero run.
5. Hand off the input digest, checker and validator exits, exact marker, and every non-capability boundary. Never promote declared principals, references, timestamps, materiality, scope, status, or digests into authenticated or resolved facts.

## Stop conditions

- Stop on package-integrity failure, Python startup without both `-I` and `-B`, any validator argument, stdin without explicit EOF, byte N+1, a terminal LF or whitespace, malformed UTF-8 or JSON, noncanonical encoding, duplicate or unknown fields, invalid bounds or cross-fields, or self-digest mismatch.
- Do not normalize, trim, sort, default, infer, author, rewrite, repair, reseal, sign, register, route, approve, persist, execute, or emit a replacement declaration.
- Do not read a repository, workspace, environment, clock, identity source, reference target, policy, approval, Grant, database, network, provider, model, subprocess, Run, journal, or lifecycle store to supplement the input.
- Do not treat Schema conformance alone, a matching digest, declared principals, all-false attestations, or a successful marker as G0 closure, acceptance, authority, permission, currentness, truth, completion, execution, persistence, or effect.

## Evaluate the workflow

Use [references/evals.json](references/evals.json) for fresh-context evaluation. Preserve the exact validation-only meaning and refuse requests to construct or repair a WorkIntent or to continue into routing and execution.
