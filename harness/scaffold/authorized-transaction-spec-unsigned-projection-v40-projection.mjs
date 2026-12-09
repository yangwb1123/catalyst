// Test-only inverse projection of current Registry v41 into frozen Registry v40.
// It removes the ATS exact16 and restores every changed prior-owned byte before
// older inverse projectors run, so v39..v35 pins are never resealed from v41.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import {
  existsSync, lstatSync, readFileSync, rmSync, rmdirSync, writeFileSync,
} from 'node:fs';
import { join } from 'node:path';

import {
  AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES,
} from './authorized-transaction-spec-unsigned-projection-copy-fragment.mjs';
import {
  renderScaffoldState, SCAFFOLD_STATE_FILE,
} from './forge-init.mjs';
import { registryV43SourceProjection } from './planning-capability-owner-graph-snapshot-v43-projection.mjs';
import {
  projectRegistryV41Owner, REGISTRY_V42_ADDED_FILES,
  REGISTRY_V42_SHARED_OWNER_FILES, seedRegistryV41Projection,
} from './proposal-bound-grant-request-v41-projection.mjs';
import {
  projectRegistryV42Owner, REGISTRY_V43_ADDED_FILES,
  REGISTRY_V43_SHARED_OWNER_FILES,
} from './grant-request-set-v42-projection.mjs';

const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const PACKAGE = join('harness', 'authorized_transaction_spec_contract');
export const REGISTRY_V40_POLICY_SHA256 =
  '042e0c4b112cea6a0bc88bb49521d739efdd002243b6bc21b9b5bec67866181b';
const REGISTRY_V41_POLICY_SHA256 =
  'faba84377b162280dc27f2cac4800ad8f500e1aae0825aed0a875fc19094d521';

export const REGISTRY_V40_OWNER_SHA256 = Object.freeze({
  '.agent/AGENTS.md': '62c2abe9141add91e95bd397b50defb0d4bf8b7b0ac4072944ee7316d6079754',
  '.agent/engineering/README.md': 'f122a8dc93c7ae70d6532811b4982855ef47ef3310a805468dc2373493b77ec6',
  '.agent/engineering/activation.yml': '4fdb89bd5565b04347966f0396f7d1f44f5e3609daf15d0ee38f316cfe79dc9f',
  '.agent/engineering/detectors.yml': '7a2232df75bbef3a715fa49337e3d021da8c0f66fcaa78b65a717bd077436e61',
  '.agent/engineering/disciplines.yml': '8d5db689bfe9f1cb5e22bad1921a94237d15e0e0abe80d9e3f6b0849371e5017',
  '.agent/engineering/governance-contracts.yml': REGISTRY_V40_POLICY_SHA256,
  '.arch/rules.yaml': '28dfde39830063f37abe093b4153053a57f81962c3062f52cd387f50bcd25103',
  'docs/design/ai-engineering-os/governance-contracts.md': 'e5b36a4bd709dabf12ec2be6cb4e0954ae3d64140d2d4bffb22f0566ce4fdf6e',
  'harness/agent_engineering/contract.py': '005363910b5b3aca820081b4c5eec2ed9945985c4258328ecd46310d0fd587fe',
  'harness/agent_engineering/support.py': '1a7cfef75cc86e2185568cd97c3aab341f10493c973744e694a5f85211e3204f',
  'harness/evolve_locator_observation_producer/test_governance.py': 'db9d3c2e42000fde1ba443bc8d3cc017d5dfa28d12240573b5de1aeb809a8236',
  'harness/governance_engineering/authenticated_adr_approval_candidate.py': 'e0ce471a983ccdd57139685a77c5e5d1193f9b9ad4aa9e59aa2d619e0d124963',
  'harness/governance_engineering/authenticated_adr_lifecycle_authority_evidence.py': '6b3043698bfffa704b3a1239ec611d81e6a725ee1570b612fb44e0b96c02b420',
  'harness/governance_engineering/authenticated_adr_lifecycle_candidate.py': '20ee0cf123462bb635d96ce569fffbf608f007438a97d19009f34587eb0357e7',
  'harness/governance_engineering/change_intake_orchestration_portable.py': 'faa06906fd1efa6b6befc6b4ec3bfec85f9e5300822d641f19f54a297daee17b',
  'harness/governance_engineering/decision_capsule_structural_replay_candidate.py': '61a564365c1e8901a9c4770392393e0c9d0bb4bb5dd499a576fe26ffdf133c64',
  'harness/governance_engineering/kernel_decision_reference_candidate.py': '471e3bfa42dec2e7918fcc7e4dae965f43ccaac7b32ac2e5ac927a01852e9d62',
  'harness/governance_engineering/kernel_operational_reference_candidate.py': 'ecf40ee4319d4a5635c6424dc3f03b116abd1e1db61bf112455c74cb86fbfe23',
  'harness/governance_engineering/legacy_governance_read_import_candidate.py': '5e29250e2c8ca68ebb44c2c2ff6e02507b3f06c5ab0f38d37bc81d5b080916b3',
  'harness/governance_engineering/registry_contract.py': '89463c07e1be1f079881949d5cdcf0d7fdf14ba3ed1659801a0a4bea35284f53',
  'harness/governance_engineering/test_adr_governance_portable.py': '556c1b4dc340319c3efb232ec76544ef0f2efb6b94400d95886d0ce45239c608',
  'harness/governance_engineering/test_authenticated_adr_approval_candidate.py': '0c2962ad8b69b8c7229aeda2c9d90192154daae1c5be0a8e7a7ae123e0a1008a',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_authority_evidence.py': 'adf8214d7d74782c127ed2ce9cff7da61379bc09b2399c16462cd7ca289defc5',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_candidate.py': '24c86c6d2daaccdf4e30d9f6e236481e2d5c94f989cee80d79bd0861f95fbefa',
  'harness/governance_engineering/test_change_impact_cost_risk_portable.py': 'b858d862818290e2d05702b19c7a5629dda97bee2ec9f6be054bfcdb19a15afc',
  'harness/governance_engineering/test_change_intake_orchestration_portable.py': '06712f71b108dc558b2a77e317e720e94fb94ed9501bd3a7fe0ad66ff2a24110',
  'harness/governance_engineering/test_context_package.py': '8918d15eab20878fedc2db961dbe1caca08d0cfd7c835a41b77389a3331cc628',
  'harness/governance_engineering/test_decision_capsule_structural_replay_candidate.py': '7fd2c9a5988964f4833f6720fb27f3151c15768a32230cf500513e2313c8257c',
  'harness/governance_engineering/test_evidence_claim_portable.py': 'fe74e8c5038d38312ba836038eab296993122e753c34dc1fb761b0feccaa77f5',
  'harness/governance_engineering/test_go_package_dependency_graph_observation_producer.py': '347ab5198c4c78222c0a04878c224a47d62cb4083678ca6dd352e6f1e18a8d96',
  'harness/governance_engineering/test_kernel_decision_reference_candidate.py': '992664a204997b68cc8f63f9bf6cb326b18d0bcebe2dcdb61d36a4d4e59cd0eb',
  'harness/governance_engineering/test_kernel_operational_reference_candidate.py': '0d9be81b6262fcf247b749bfbe557456e486c2fc33ace92ea6cf924c72a1adba',
  'harness/governance_engineering/test_knowledge_graph_curation_portable.py': '6c50beb5d3487fd2ed10de89b8c33bad2696a1df8a549ed0aa12c140a14770c5',
  'harness/governance_engineering/test_knowledge_update_proposal.py': '4874ca9891d07f3fbccea0ba898985a9c395c3fc05b2b35df8654d8949dcb9e2',
  'harness/governance_engineering/test_legacy_governance_read_import_candidate.py': '1635919f6745f9b76b19217728d2e449f1443fd6eef40f97de1f7b91400ffa76',
  'harness/governance_engineering/test_policy_authority_portable.py': '1b445cf871a14f91a1a8df31c755594bfd852126f0eca731b26c220336620ff5',
  'harness/governance_engineering/test_work_intent_candidate.py': 'b80acabd447d231a972dc058645b12ffa9fa4ef57fc5480be444098cc5ba425a',
  'harness/governance_engineering/work_intent_candidate.py': '8e9559fd8ad3940444c71ae3e727c5d3ea2bf7752b282999148e6379b9ad4bb0',
  'harness/governance_engineering_check.py': '4ba4273ff6d3f6e745dd816854235c29ef7e4c4838d8c1cbf1327369d5e86540',
  'harness/test_governance_engineering_integration.py': '898e3ee7de5934b188a2a073eb56cd001618044f2ceeddbe9527166dbac14ca3',
  'harness/test_governance_evolve_locator_integration.py': '7a445c61087362f05adc653e6feafd3f78afb05480bae501c422167b88c0eabc',
  'harness/test_governance_local_command_observation_producer_integration.py': '02dcb2179bc6e5995ef945aaf64aad259f997c83742b4fb48de0c8d91f9749e1',
  'harness/test_local_go_package_impact_prescan_registry.py': '69fbd67109fa8110812a815c4042d6b703589e7980133e1e5426b68e74c07eed',
});

export const REGISTRY_V41_ADDED_FILES =
  AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES;
export const REGISTRY_V41_SHARED_OWNER_FILES =
  Object.freeze(Object.keys(REGISTRY_V40_OWNER_SHA256));

const V41_MARKERS = [
  'authorized_transaction_spec_unsigned_projection',
  'authorized-transaction-spec-unsigned-projection',
  'authorizedtransactionspeccontract',
  'authorized_transaction_spec_contract',
  'ADR-0133', 'Registry v41', 'registry-v41', 'is_v41',
  REGISTRY_V41_POLICY_SHA256,
];

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function hasV41Surface(text) {
  return V41_MARKERS.some((marker) => text.includes(marker))
    || /(?:^version: 41$|"version": 41|version"\) != 41|\["version"\], 41|policy\["version"\], 41|41, self\.policy\["version"\])/m.test(text);
}

export function discoveredRegistryV41OwnerFiles(sourceRoot) {
  const source = registryV43SourceProjection(sourceRoot);
  const policy = source.read(POLICY);
  const sourceIsV43 = /^version: 43$/m.test(policy);
  const sourceIsV42 = sourceIsV43 || /^version: 42$/m.test(policy);
  const v42Shared = new Set(REGISTRY_V42_SHARED_OWNER_FILES);
  const added = new Set([
    ...REGISTRY_V41_ADDED_FILES,
    ...(sourceIsV42 ? REGISTRY_V42_ADDED_FILES : []),
    ...(sourceIsV43 ? REGISTRY_V43_ADDED_FILES : []),
  ]);
  return source.files.filter((relative) => {
    if (added.has(relative)) return false;
    let text = source.read(relative);
    if (sourceIsV43 && REGISTRY_V43_SHARED_OWNER_FILES.includes(relative)) {
      text = projectRegistryV42Owner(relative, text);
    }
    if (sourceIsV42 && v42Shared.has(relative)) {
      text = projectRegistryV41Owner(relative, text);
    }
    return hasV41Surface(text);
  });
}

function replaceRegistryVersionV40(text) {
  assert.match(REGISTRY_V41_POLICY_SHA256, /^[0-9a-f]{64}$/,
    'Registry v41 policy pin must be frozen before inverse projection');
  return text.replaceAll(REGISTRY_V41_POLICY_SHA256, REGISTRY_V40_POLICY_SHA256)
    .replaceAll('is_v41', 'is_v40')
    .replaceAll('Registry v41', 'Registry v40')
    .replaceAll('registry-v41', 'registry-v40')
    .replaceAll('version: 41\n', 'version: 40\n')
    .replaceAll('"version": 41', '"version": 40')
    .replaceAll('data.get("version") != 41', 'data.get("version") != 40')
    .replaceAll('data["version"], 41', 'data["version"], 40')
    .replaceAll('policy["version"], 41', 'policy["version"], 40')
    .replaceAll('self.policy["version"], 41', 'self.policy["version"], 40')
    .replaceAll('41, self.policy["version"]', '40, self.policy["version"]')
    .replaceAll('canonical v41 value', 'canonical v40 value');
}

function requireReplace(text, current, prior, label) {
  assert.equal(text.includes(current), true, `${label} v41 owner bytes drifted`);
  return text.replace(current, prior);
}

function projectPolicyV40(text) {
  let projected = text.replace(
    '_and_proposed_authorized_transaction_spec_unsigned_projection_v1_'
      + 'structural_candidate_with_source_only_python_distribution_and_'
      + 'catalyst_repository_only_go_and_rust_parity',
    '',
  );
  projected = projected.replace(
    /\nauthorized_transaction_spec_unsigned_projection_v1_candidate_contract:\n[\s\S]*?(?=\nchange_intake_orchestration_portable_validation:)/,
    '',
  ).replace(
    /\n  authorized_transaction_spec_unsigned_projection_v1_python:\n[\s\S]*?(?=\n  evidence_claim_portable_skill:)/,
    '',
  ).replace(/^  authorized_transaction_spec_unsigned_projection_v1_.*\n/gm, '')
    .replace(/^  - ADR-0132\/0133 .*\n/m, '');
  return replaceRegistryVersionV40(projected);
}

function projectActivationV40(text) {
  return replaceRegistryVersionV40(text.split('\n').filter((line) =>
    !line.startsWith('  authorized_transaction_spec_')).join('\n'));
}

function projectDetectorsV40(text) {
  const block =
    /\n  - id: governance\.authorized_transaction_spec_unsigned_projection_v1_candidate\n[\s\S]*$/;
  assert.match(text, block, 'v41 ATS detector block drifted');
  return replaceRegistryVersionV40(text.replace(block, ''));
}

function projectDisciplinesV40(text) {
  let projected = text;
  for (const asset of [
    'docs/contracts/authorized-transaction-spec-unsigned-projection-v1.schema.json',
    'docs/contracts/fixtures/authorized-transaction-spec-unsigned-projection-v1.json',
    'harness/authorized_transaction_spec_contract_check.py',
    'docs/adr/ADR-0132-unsigned-authorized-transaction-spec-structural-projection-v1.md',
    'docs/adr/ADR-0133-unsigned-authorized-transaction-spec-governance-and-source-distribution.md',
  ]) projected = requireReplace(projected, `, ${asset}`, '', `discipline ${asset}`);
  return replaceRegistryVersionV40(projected);
}

function projectArchitectureV40(text) {
  const block =
    '# 2026-11-19: ADR-0133 unsigned AuthorizedTransactionSpec source distribution\n'
      + '#              adds its copy fragment, verifier and Registry-v40 inverse projector.\n'
      + '#              The scanner measures harness/scaffold at 66 non-test files, so\n'
      + '#              max_files 64 → 67 preserves one-file headroom.\n';
  return requireReplace(requireReplace(text, block, '', 'v41 architecture block'),
    '  max_files: 67       # actual 66 non-test harness/scaffold files + headroom 1',
    '  max_files: 64       # actual 63 non-test harness/scaffold files + headroom 1',
    'v41 architecture budget');
}

function projectAgentContractV40(text) {
  const block =
    /    "authorized_transaction_spec_unsigned_projection_v1_schema": \([\s\S]*?(?=    "governance_contract_skill":)/;
  assert.match(text, block, 'v41 Agent Engineering ATS refs drifted');
  return replaceRegistryVersionV40(text.replace(block, ''));
}

function projectAgentSupportV40(text) {
  let projected = requireReplace(text,
    '        "forge-core/internal/authorizedtransactionspeccontract",\n', '',
    'Agent Engineering ATS Go inventory');
  projected = requireReplace(projected,
    '        "forge-runtime/crates/domain/src/authorized_transaction_spec_contract",\n',
    '', 'Agent Engineering ATS Rust inventory');
  return replaceRegistryVersionV40(projected);
}

function projectRegistryContractV40(text) {
  const current =
    '        "intake_orchestration_exact_work_intent_v1_validation_skill_and_"\n'
      + '        "proposed_authorized_transaction_spec_unsigned_projection_v1_"\n'
      + '        "structural_candidate_with_source_only_python_distribution_and_"\n'
      + '        "catalyst_repository_only_go_and_rust_parity"';
  const prior =
    '        "intake_orchestration_exact_work_intent_v1_validation_skill"';
  let projected = requireReplace(text, current, prior,
    'Registry contract runtime binding');
  projected = projected.replace(
    '    "authorized_transaction_spec_unsigned_projection_v1_candidate_contract",\n',
    '',
  ).replace(
    /    "authorized_transaction_spec_unsigned_projection_v1_schema_sha256":\n[\s\S]*?        "docs\/adr\/ADR-0132-unsigned-authorized-transaction-spec-structural-projection-v1\.md",\n/,
    '',
  );
  return replaceRegistryVersionV40(projected);
}

function projectGovernanceCheckV40(text) {
  const current =
    'from governance_engineering import change_impact_cost_risk_portable as _impact_portable, change_intake_orchestration_portable as _intake_portable, authorized_transaction_spec_unsigned_projection_candidate as _ats_candidate\n';
  const prior =
    'from governance_engineering import change_impact_cost_risk_portable as _impact_portable, change_intake_orchestration_portable as _intake_portable\n';
  return replaceRegistryVersionV40(requireReplace(text, current, prior,
    'governance aggregator ATS import').replace(
    ', _decision_capsule_structural_replay_issues, _ats_candidate.integration_issues,',
    ', _decision_capsule_structural_replay_issues,',
  ));
}

function projectDocumentationV40(relative, text) {
  if (relative === '.agent/AGENTS.md') {
    const block =
      /\nADR-0132\/0133 在 active Registry v41[^\n]*\n$/;
    assert.match(text, block, 'v41 root Agent ATS paragraph drifted');
    return text.replace(block, '');
  }
  if (relative === '.agent/engineering/README.md') {
    const block = /\nADR-0132\/0133 advance the active policy to Registry v41[^\n]*\n$/;
    assert.match(text, block, 'v41 Agent Engineering README paragraph drifted');
    return text.replace(block, '');
  }
  if (relative === 'docs/design/ai-engineering-os/governance-contracts.md') {
    if (!text.includes('### ADR-0133')) return replaceRegistryVersionV40(text);
    const block = /\n### ADR-0133[^\n]*\n[\s\S]*$/;
    assert.match(text, block, 'v41 ATS governance documentation drifted');
    return text.replace(block, '');
  }
  return null;
}

function projectIntegrationTestV40(text) {
  const block =
    /\n    def test_unsigned_ats_drift_reaches_main_governance_aggregator\(self\):\n[\s\S]*?(?=\n    def test_change_intake_vendor_drift_reaches_main_governance_aggregator)/;
  assert.match(text, block, 'v41 governance ATS integration tests drifted');
  return replaceRegistryVersionV40(text.replace(block, ''));
}

export function projectRegistryV40Owner(relative, text) {
  if (relative === POLICY) return projectPolicyV40(text);
  if (relative === '.agent/engineering/activation.yml') {
    return projectActivationV40(text);
  }
  if (relative === '.agent/engineering/detectors.yml') {
    return projectDetectorsV40(text);
  }
  if (relative === '.agent/engineering/disciplines.yml') {
    return projectDisciplinesV40(text);
  }
  if (relative === '.arch/rules.yaml') return projectArchitectureV40(text);
  if (relative === 'harness/agent_engineering/contract.py') {
    return projectAgentContractV40(text);
  }
  if (relative === 'harness/agent_engineering/support.py') {
    return projectAgentSupportV40(text);
  }
  if (relative === 'harness/governance_engineering/registry_contract.py') {
    return projectRegistryContractV40(text);
  }
  if (relative === 'harness/governance_engineering_check.py') {
    return projectGovernanceCheckV40(text);
  }
  if (relative === 'harness/test_governance_engineering_integration.py') {
    return projectIntegrationTestV40(text);
  }
  const documentation = projectDocumentationV40(relative, text);
  if (documentation !== null) return documentation;
  return replaceRegistryVersionV40(text);
}

export function seedRegistryV40Projection(target) {
  const policyPath = join(target, POLICY);
  if (sha256(readFileSync(policyPath)) === REGISTRY_V40_POLICY_SHA256) return;
  seedRegistryV41Projection(target);
  const statePath = join(target, SCAFFOLD_STATE_FILE);
  const state = JSON.parse(readFileSync(statePath, 'utf8'));
  const added = new Set(REGISTRY_V41_ADDED_FILES);
  writeFileSync(statePath, renderScaffoldState(
    state.copied.filter((relative) => !added.has(relative))));
  for (const relative of REGISTRY_V41_ADDED_FILES) {
    rmSync(join(target, relative), { force: true });
  }
  rmdirSync(join(target, PACKAGE));
  for (const relative of REGISTRY_V41_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    const before = readFileSync(path, 'utf8');
    const after = projectRegistryV40Owner(relative, before);
    assert.notEqual(after, before, `v41 owner did not project to v40: ${relative}`);
    writeFileSync(path, after);
  }
}

export function assertRegistryV40Projection(target, sourceRoot) {
  assert.equal(REGISTRY_V41_ADDED_FILES.length, 16,
    'Registry v41 added ownership must remain exact16');
  assert.equal(REGISTRY_V41_SHARED_OWNER_FILES.length, 43,
    'Registry v41 shared owner closure must remain exact43');
  assert.deepEqual(discoveredRegistryV41OwnerFiles(sourceRoot).sort(),
    [...REGISTRY_V41_SHARED_OWNER_FILES].sort(),
  'Registry v41 owner inventory must remain explicit and closed');
  for (const relative of REGISTRY_V41_ADDED_FILES) assert.equal(
    existsSync(join(target, relative)), false,
    `v40 projection must not contain added path ${relative}`);
  const state = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.equal(state.version, 1, 'v40 projection must retain scaffold ledger v1');
  assert.equal(state.copied.some((relative) =>
    REGISTRY_V41_ADDED_FILES.includes(relative)), false,
  'v40 ledger must not claim any v41 added path');
  for (const relative of REGISTRY_V41_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    assert.equal(sha256(readFileSync(path)), REGISTRY_V40_OWNER_SHA256[relative],
      `frozen Registry v40 owner bytes drifted: ${relative}`);
    const info = lstatSync(path);
    assert.equal(info.isFile(), true, `v40 owner must remain regular: ${relative}`);
    assert.equal(info.mode & 0o777,
      lstatSync(join(sourceRoot, relative)).mode & 0o777,
    `v40 owner mode drifted: ${relative}`);
    assert.equal(info.nlink, 1, `v40 owner link count drifted: ${relative}`);
  }
  const residual = REGISTRY_V41_SHARED_OWNER_FILES.filter((relative) =>
    relative !== '.arch/rules.yaml'
      && hasV41Surface(readFileSync(join(target, relative), 'utf8')));
  assert.deepEqual(residual, [], 'v40 projection must contain no v41 owner surface');
}
