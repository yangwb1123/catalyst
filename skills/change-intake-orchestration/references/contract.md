# WorkIntent v1 portable validation contract

Use this package only to validate one already-authored, sealed, exact canonical `forgeos.work-intent/v1` declaration. The package is the narrow portable structural branch proposed by ADR-0131; it does not implement the broader change-intake orchestration capability.

## Supplied-bytes boundary

Invoke exactly from the package root:

```text
python3 -I -B scripts/validate_declared_work_intent.py < WORK_INTENT.exact.json
```

The adapter accepts zero arguments. Stdin is the complete exact declaration, at most 262,144 bytes, read through explicit EOF. The semantic payload has no terminal LF or whitespace. Temporary nonblocking exhaustion, `None`, non-byte reads, a writer-open pipe without EOF, and byte N+1 fail closed. The adapter never trims, normalizes, repairs, reseals, returns, or persists the input.

Loading the closed vendored implementation reads package code. Validation itself reads no path, repository, workspace, environment, network, provider, model, database, subprocess, clock, credential, identity source, reference target, approval, Grant, Run, journal, policy, or lifecycle state. Shell redirection and interpreter startup are host operations outside this package and require their own authorization.

## Frozen artifacts

`references/work-intent-v1.schema.json` is an exact byte copy of the WorkIntent v1 structural Schema with SHA-256 `3b02fab59eae8767c86caaa73d0830adcbd92825045b7f27db0c3eca5ee10e01`.

`references/fixtures/work-intent-v1.json` is the exact repository golden fixture with SHA-256 `8e80553677ebf9f6548a15be4c3cb4ccc8aa6825010a20f2e890e91d1cd7ed7b`. Its physical fixture framing is canonical instance bytes followed by exactly one LF. The validator consumes the semantic instance bytes before that fixture LF and deliberately rejects the complete physical fixture file; it never strips the LF for a caller.

The six files under `scripts/_vendor/work_intent_contract/` are byte-exact copies of the authoritative Python semantic leaf. Schema validation alone is insufficient. The semantic implementation additionally enforces the exact field set, canonical JSON, recursive limits, all cross-field rules, and the domain-separated self-digest.

## Exact declaration semantics

The declaration is compact canonical UTF-8 JSON with recursively sorted keys and no BOM, terminal LF, whitespace, duplicate keys, floats, non-finite numbers, forbidden Unicode controls or bidi scalars, unsupported values, or integers outside signed int64. JSON depth is at most 8; objects contain at most 32 fields; arrays contain at most 256 items; strings contain at most 16,384 UTF-8 bytes. Narrower member and aggregate limits remain authoritative in the vendored semantic leaf.

The exact top-level record fixes `api_version=forgeos.work-intent/v1`, `kind=WorkIntent`, `canonicalization=forgeos.canonical-json/v1`, `status=declared_unassessed`, and `freshness=not_evaluated`. Every attestation is exactly false. Principal, binding, origin, intent, materiality, local artifact, snapshot, Claim, and Evidence members are shape checked only. Reference targets are not read or resolved.

`work_intent_sha256` is SHA-256 over domain `forgeos.work-intent.v1` plus NUL and the canonical record with both identity fields blank. `work_intent_id` must equal `work-intent-` plus that digest. This detects byte and declaration drift; it authenticates no author, publisher, owner, requester, origin, repository, host, interpreter, time, or state.

## Process framing

Success stdout is exactly this ASCII marker plus one LF, with empty stderr:

```text
STRUCTURALLY_VALID_DECLARED_WORK_INTENT_V1 (exact caller-supplied declaration only; no origin authentication, reference resolution, G0, routing, Run or RunJournal existence, lifecycle, approval, authentication, authority, completion, effect, execution, freshness, materiality, ownership, permission, persistence, scope, or truth attestation)
```

- `0`: exact supplied bytes satisfy the frozen WorkIntent v1 semantic contract;
- `1`: input, EOF, contract loading, semantic validation, resource bound, or output failed;
- `2`: one or more arguments were supplied.

Validation completes before marker emission. Output write or flush failure can still leave partial or indeterminate bytes. Only exit `0` with the exact complete marker and empty stderr is success. Every input or semantic failure emits empty stdout and the same bounded generic rejection; it does not echo input bytes or semantic details.

Both public scripts require `python3 -I -B` before non-built-in imports. This excludes the script directory, current directory, `PYTHONPATH`, user site, and bytecode writes as entrypoint import inputs. It does not authenticate or isolate the interpreter, standard library, system site, startup, package publisher, host, or shell.

The package checker accepts zero arguments or one explicit package root. It requires descriptor-relative no-follow observation, regular single-link files, exact modes, sizes and digests, a bounded canonical manifest, a closed file and directory set, portable non-aliasing paths, exactly two direct SKILL references, and repeated identity checks. It proves only the bytes observed during its bounded run; it cannot atomically bind a separately started validator.

## Authority and orchestration boundary

A positive result means only that one exact caller-supplied sealed declaration satisfies the frozen structural contract. It does not authenticate origin, requester, owner or publisher; resolve Claim, Evidence, artifact or snapshot references; determine freshness, materiality, scope, cost or risk; close G0; register or route work; construct a DAG or plan; create a Run or RunJournal; decide approval, Grant, permission or policy; persist state; execute effects; establish truth or completion; or finish the `change-intake-orchestration` parent capability.
