// ADR-0136/0137 proposal-bound GrantRequestSet structural aggregation.
// Exactly sixteen Python/source-governance files are copied. Catalyst Go/Rust
// parity and runtime registration remain repository-only.
import { join } from 'node:path';

const PACKAGE = join('harness', 'grant_request_set_contract');

export const GRANT_REQUEST_SET_COPIED_FILES = [
  join('docs', 'adr',
    'ADR-0136-grant-request-set-proposal-bound-structural-aggregation-v1.md'),
  join('docs', 'contracts', 'grant-request-set-v1.schema.json'),
  join('docs', 'contracts', 'fixtures', 'grant-request-set-v1.json'),
  ...[
    '__init__.py', 'codec.py', 'constants.py', 'fixture.py', 'matrix.py',
    'relations.py', 'request_set.py', 'shape.py',
  ].map((name) => join(PACKAGE, name)),
  join('harness', 'grant_request_set_contract_check.py'),
  join('harness', 'test_grant_request_set_contract.py'),
  join('docs', 'adr', 'ADR-0137-grant-request-set-governance-registry-v43.md'),
  join('harness', 'governance_engineering', 'grant_request_set_candidate.py'),
  join('harness', 'governance_engineering', 'test_grant_request_set_candidate.py'),
];

export const GRANT_REQUEST_SET_EXPECTED_FILES = GRANT_REQUEST_SET_COPIED_FILES;
