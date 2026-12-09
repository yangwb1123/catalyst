// ADR-0132/0133 unsigned AuthorizedTransactionSpec structural projection.
// Exactly sixteen Python/source-governance files are copied. Catalyst Go/Rust
// parity and runtime registration remain repository-only.
import { join } from 'node:path';

const PACKAGE = join('harness', 'authorized_transaction_spec_contract');

export const AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_COPIED_FILES = [
  join('docs', 'adr',
    'ADR-0132-unsigned-authorized-transaction-spec-structural-projection-v1.md'),
  join('docs', 'contracts',
    'authorized-transaction-spec-unsigned-projection-v1.schema.json'),
  join('docs', 'contracts', 'fixtures',
    'authorized-transaction-spec-unsigned-projection-v1.json'),
  ...[
    '__init__.py', 'closure.py', 'codec.py', 'constants.py', 'fixture.py',
    'projection.py', 'relations.py', 'shape.py',
  ].map((name) => join(PACKAGE, name)),
  join('harness', 'authorized_transaction_spec_contract_check.py'),
  join('harness', 'test_authorized_transaction_spec_contract.py'),
  join('docs', 'adr',
    'ADR-0133-unsigned-authorized-transaction-spec-governance-and-source-distribution.md'),
  join('harness', 'governance_engineering',
    'authorized_transaction_spec_unsigned_projection_candidate.py'),
  join('harness', 'governance_engineering',
    'test_authorized_transaction_spec_unsigned_projection_candidate.py'),
];

export const AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES =
  AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_COPIED_FILES;
