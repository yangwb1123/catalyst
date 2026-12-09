// ADR-0131 portable distribution of the existing ADR-0077 WorkIntent v1
// structural validator only. Canonical WorkIntent sources remain universal;
// Catalyst Go/Rust, runtime state and host installation are never copied.
import { join } from 'node:path';

const PACKAGE_ROOT = join('skills', 'change-intake-orchestration');
const VENDOR_ROOT = join(
  PACKAGE_ROOT, 'scripts', '_vendor', 'work_intent_contract',
);

const VENDOR_FILES = [
  '__init__.py', 'codec.py', 'constants.py', 'fixture.py', 'record.py', 'shape.py',
].map((name) => join(VENDOR_ROOT, name));

export const CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES = [
  join(PACKAGE_ROOT, 'SKILL.md'),
  join(PACKAGE_ROOT, 'agents', 'openai.yaml'),
  join(PACKAGE_ROOT, 'references', 'contract.md'),
  join(PACKAGE_ROOT, 'references', 'evals.json'),
  join(PACKAGE_ROOT, 'references', 'fixtures', 'work-intent-v1.json'),
  join(PACKAGE_ROOT, 'references', 'work-intent-v1.schema.json'),
  join(PACKAGE_ROOT, 'references', 'package-manifest.json'),
  join(PACKAGE_ROOT, 'scripts', '_vendor', '__init__.py'),
  ...VENDOR_FILES,
  join(PACKAGE_ROOT, 'scripts', 'check_package.py'),
  join(PACKAGE_ROOT, 'scripts', 'validate_declared_work_intent.py'),
  join(PACKAGE_ROOT, 'tests', 'test_package_integrity.py'),
  join(PACKAGE_ROOT, 'tests', 'test_portable_adapter.py'),
];

export const CHANGE_INTAKE_ORCHESTRATION_COPIED_FILES = [
  join('docs', 'adr',
    'ADR-0131-portable-change-intake-work-intent-validation-skill.md'),
  join('harness', 'governance_engineering',
    'change_intake_orchestration_portable.py'),
  join('harness', 'governance_engineering',
    'test_change_intake_orchestration_portable.py'),
  ...CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES,
];

export const CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES =
  CHANGE_INTAKE_ORCHESTRATION_COPIED_FILES;
