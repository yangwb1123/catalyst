// ADR-0134/0135 proposal-bound GrantRequest structural binding.
// Exactly sixteen Python/source-governance files are copied. Catalyst Go/Rust
// parity and runtime registration remain repository-only.
import { join } from 'node:path';

const PACKAGE = join('harness', 'proposal_bound_grant_request_contract');

export const PROPOSAL_BOUND_GRANT_REQUEST_COPIED_FILES = [
  join('docs', 'adr',
    'ADR-0134-proposal-bound-grant-request-structural-binding-v1.md'),
  join('docs', 'contracts', 'proposal-bound-grant-request-v1.schema.json'),
  join('docs', 'contracts', 'fixtures', 'proposal-bound-grant-request-v1.json'),
  ...[
    '__init__.py', 'closure.py', 'codec.py', 'constants.py', 'fixture.py',
    'relations.py', 'request.py', 'shape.py',
  ].map((name) => join(PACKAGE, name)),
  join('harness', 'proposal_bound_grant_request_contract_check.py'),
  join('harness', 'test_proposal_bound_grant_request_contract.py'),
  join('docs', 'adr',
    'ADR-0135-proposal-bound-grant-request-governance-registry-v42.md'),
  join('harness', 'governance_engineering',
    'proposal_bound_grant_request_candidate.py'),
  join('harness', 'governance_engineering',
    'test_proposal_bound_grant_request_candidate.py'),
];

export const PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES =
  PROPOSAL_BOUND_GRANT_REQUEST_COPIED_FILES;
