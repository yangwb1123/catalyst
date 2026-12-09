// Test-only inverse projection of current Registry v43 through frozen Registry
// v42 into Registry v41, preserving every historical owner pin.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import {
  existsSync, lstatSync, readFileSync, rmSync, rmdirSync, writeFileSync,
} from 'node:fs';
import { join } from 'node:path';

import {
  PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES,
} from './proposal-bound-grant-request-copy-fragment.mjs';
import {
  renderScaffoldState, SCAFFOLD_STATE_FILE,
} from './forge-init.mjs';
import { registryV43SourceProjection } from './planning-capability-owner-graph-snapshot-v43-projection.mjs';
import {
  projectRegistryV42Owner, REGISTRY_V43_ADDED_FILES,
  REGISTRY_V43_SHARED_OWNER_FILES, seedRegistryV42Projection,
} from './grant-request-set-v42-projection.mjs';

const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const PACKAGE = join('harness', 'proposal_bound_grant_request_contract');
export const REGISTRY_V41_POLICY_SHA256 =
  'faba84377b162280dc27f2cac4800ad8f500e1aae0825aed0a875fc19094d521';
// Replaced only after the complete Registry v42 policy is frozen.
const REGISTRY_V42_POLICY_SHA256 =
  'bb718fe1c8ee96b43512b81f7517abf1fde2d66893dfbaa03a23bf61f5509c82';

export const REGISTRY_V41_OWNER_SHA256 = Object.freeze({
  '.agent/AGENTS.md': '1675419005038609a662f1d5184d3c021cbb20116edcc97faac411d346a216fd',
  '.agent/engineering/README.md': '82bec2d3f178575cf7216ac631c3f6aa37ce9d46a79cfd004cf7a75199de548f',
  '.agent/engineering/activation.yml': 'db3610e2c12fa29451af11d6e573b2e4515a07d6f57685ca0a72175d021323ec',
  '.agent/engineering/detectors.yml': 'aa3b4b0ea661c075fdf98826aacc67bf68175044c79ed02c1a3c17ad6ba20282',
  '.agent/engineering/disciplines.yml': 'd13c8c55420fbf62f206541639c60a23cd5dac42b1b991e29eca51d7c830712c',
  [POLICY]: REGISTRY_V41_POLICY_SHA256,
  '.arch/rules.yaml': '76f8a1040031c67a7d52ff8fd7ef8e404867b16017ae21b979018f41f54ead0b',
  'docs/design/ai-engineering-os/governance-contracts.md': '0653fe8dbf5929aa766e8ce202230a1eed7523b81742f7a99f35387091df4bde',
  'harness/agent_engineering/contract.py': '6746c2428f1e14f71cd6c0c3a73710507a4bb0fbae2b468d393b4d2ef3d88b5e',
  'harness/agent_engineering/support.py': '4d87f60410745661dd3484415866c2ac2620eb30968238b79e02d3b11d936170',
  'harness/evolve_locator_observation_producer/test_governance.py': 'e4f8c0521c5b98ff69cf8816118513168cbe4355d43088c5614cd810535d5ba4',
  'harness/governance_engineering/authenticated_adr_approval_candidate.py': 'abaa92cc05a5ae39ac2c7e97f05fd8c8fd92dc66fb6283bf711761a22e847be7',
  'harness/governance_engineering/authenticated_adr_lifecycle_authority_evidence.py': '3478743bab03249b7de5f9f48430d5f44a0e78f1bf070d41f195bb43b9f0512c',
  'harness/governance_engineering/authenticated_adr_lifecycle_candidate.py': 'acc2ec5ab5f86bfb995779645fb612c3bd928687ba3652a1c4de5020452bf180',
  'harness/governance_engineering/change_intake_orchestration_portable.py': 'f7a208a3a143dfbed787a84cd7064b0a7ff6e5019043f2e7c18e35ed2bc461a8',
  'harness/governance_engineering/decision_capsule_structural_replay_candidate.py': 'a6e8a34af8c0e0ebdbb3a850542f2193cb790dc4ed0db9289e810b4a755ff42f',
  'harness/governance_engineering/kernel_decision_reference_candidate.py': '529bae9410130e118c22188a548ac069246b2c989c6a14c4876af9a28e977af4',
  'harness/governance_engineering/kernel_operational_reference_candidate.py': 'aed560fb98a04789cfd073176789319302110622430778aff0e241dadd298d80',
  'harness/governance_engineering/legacy_governance_read_import_candidate.py': '3a8894f73892ac48b1cf9a97f8846de602bdd4a4cdb9b3cc96341e804dec13d5',
  'harness/governance_engineering/registry_contract.py': '4dab9ff9bfd0255e3d07c6d07ad57c6f75626c08003319d5b5503c77534d2d7a',
  'harness/governance_engineering/test_adr_governance_portable.py': '3bf08db1a3d0a14be498b129a9ae7dcaec0aac38b1607664fff18112aa3f7435',
  'harness/governance_engineering/test_authenticated_adr_approval_candidate.py': '2358aaa3bb3ae9f47ff8255b4cd13512fca70cdd677194cdf9bc94872cd37f33',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_authority_evidence.py': '39b6ac1f23e86b7ea14d8c55d7089e20829400eee3fc7423f69b3ab478e8dbae',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_candidate.py': 'b4a292c983c33a2de45437ae85589d593cccd7548cf4629d81be7afee5b4ccbb',
  'harness/governance_engineering/test_change_impact_cost_risk_portable.py': 'a3f3f9025458202cbd52c3f4e6d7c4b93303228456552c25f7feb4ea8d611148',
  'harness/governance_engineering/test_change_intake_orchestration_portable.py': 'f0a5289969c9aa06bfc8512bbc7592dbaa27fb81a92bb3d7275c3100d25d988e',
  'harness/governance_engineering/test_context_package.py': '5eaeac130f8042e1a882e6a07512b96f35df7e470c229861dc583e46622f0f1e',
  'harness/governance_engineering/test_decision_capsule_structural_replay_candidate.py': '5a29ef1579ff291145ef7325a3e93d528e8384ad3a8b301eea1bd7fcef2447aa',
  'harness/governance_engineering/test_evidence_claim_portable.py': 'c9aaa968c77ed58d712dcd780296fb8e4e3c13e19748c6db10116fa5a6e2745b',
  'harness/governance_engineering/test_go_package_dependency_graph_observation_producer.py': '8e0dba1aaaf9f9496642976355587ebc2e858eba9b4f8faeb6b2d34f1706ad57',
  'harness/governance_engineering/test_kernel_decision_reference_candidate.py': 'ef9dcc1e15fdc0a26766303713df51d5d42d9e3d7a3c3de9872f76c6cdabccef',
  'harness/governance_engineering/test_kernel_operational_reference_candidate.py': 'aba86db47ffe6f1cf6cd3cf9bfe24ed4a5f3a569ae5f5ae81df3c9cc238e0186',
  'harness/governance_engineering/test_knowledge_graph_curation_portable.py': '6bd91fa72371b52a1dce391296ce4192ba4cce4e282b495ff637da70599c8c42',
  'harness/governance_engineering/test_knowledge_update_proposal.py': '9c75227c5b6bf80f13532bceea9a20b42161311a75dc3695306d9b9a0958f81a',
  'harness/governance_engineering/test_legacy_governance_read_import_candidate.py': 'a508c14cfad6588f2fe5241a04d4902a484d05135f57c882838a0d454625ad06',
  'harness/governance_engineering/test_policy_authority_portable.py': 'bf060cf85e9cc500f9f2ccd8b77011cc6381932ee7f2416be61674aa48749b23',
  'harness/governance_engineering/test_work_intent_candidate.py': '07c36f64fa4a794d2ebcb400c95221dee68286b9e289e85c9da5da3889963c21',
  'harness/governance_engineering/work_intent_candidate.py': 'e46b7c940aadcf5425a5d77d816ac2659a5edc385680b0f17bc6ce84fa9643ce',
  'harness/governance_engineering_check.py': '1721310046f79a7c3a94c13f358a6cbca73d1e0de2362b83be847d94116ec29e',
  'harness/test_governance_engineering_integration.py': '4d55a1a812acbfed5e2794c49d4f085490d6f9966b5ca23b7610636b6c458119',
  'harness/test_governance_evolve_locator_integration.py': 'f2970b700bd66ea5f77cddd31a03deaf1d001a9d437556cdce2ce6ce06db20b9',
  'harness/test_governance_local_command_observation_producer_integration.py': '372601b0d609da737f460a610c0118856ed56dcac576d90f29f210fc155a71bd',
  'harness/test_local_go_package_impact_prescan_registry.py': '71066dc18e253e81045b80083a9b9e4781c0ea45b8e354e831aba5b76787f50f',
  'harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py': '0407b61066f4b7c09081d10376073705c876b687623c88b85b9cb2cab2f17da2',
  'harness/governance_engineering/test_authorized_transaction_spec_unsigned_projection_candidate.py': '00bd9a8ccb18ffd071b9b9a3743b82e009cf3d94fad0711e079141a0feac2345',
});

export const REGISTRY_V42_ADDED_FILES = PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES;
export const REGISTRY_V42_SHARED_OWNER_FILES =
  Object.freeze(Object.keys(REGISTRY_V41_OWNER_SHA256));

const V42_MARKERS = [
  'proposal_bound_grant_request', 'proposal-bound-grant-request',
  'proposalboundgrantrequestcontract', 'ADR-0135', 'Registry v42',
  'registry-v42', 'is_v42', REGISTRY_V42_POLICY_SHA256,
];

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function hasV42Surface(text) {
  return V42_MARKERS.some((marker) => text.includes(marker))
    || /(?:^version: 42$|"version": 42|version"\) != 42|\["version"\], 42|policy\["version"\], 42|42, self\.policy\["version"\])/m.test(text);
}

export function discoveredRegistryV42OwnerFiles(sourceRoot) {
  const source = registryV43SourceProjection(sourceRoot);
  const sourceIsV43 = /^version: 43$/m.test(source.read(POLICY));
  const added = new Set([
    ...REGISTRY_V42_ADDED_FILES,
    ...(sourceIsV43 ? REGISTRY_V43_ADDED_FILES : []),
  ]);
  return source.files.filter((relative) =>
    !added.has(relative)
      && hasV42Surface(sourceIsV43
        && REGISTRY_V43_SHARED_OWNER_FILES.includes(relative)
        ? projectRegistryV42Owner(relative, source.read(relative))
        : source.read(relative)));
}

function replaceRegistryVersionV41(text) {
  assert.match(REGISTRY_V42_POLICY_SHA256, /^[0-9a-f]{64}$/,
    'Registry v42 policy pin must be frozen before inverse projection');
  return text.replaceAll(REGISTRY_V42_POLICY_SHA256, REGISTRY_V41_POLICY_SHA256)
    .replaceAll('is_v42', 'is_v41')
    .replaceAll('Registry v42', 'Registry v41')
    .replaceAll('registry-v42', 'registry-v41')
    .replaceAll('version: 42\n', 'version: 41\n')
    .replaceAll('"version": 42', '"version": 41')
    .replaceAll('data.get("version") != 42', 'data.get("version") != 41')
    .replaceAll('data["version"], 42', 'data["version"], 41')
    .replaceAll('policy["version"], 42', 'policy["version"], 41')
    .replaceAll('self.policy["version"], 42', 'self.policy["version"], 41')
    .replaceAll('42, self.policy["version"]', '41, self.policy["version"]')
    .replaceAll('canonical v42 value', 'canonical v41 value');
}

function requireReplace(text, current, prior, label) {
  assert.equal(text.includes(current), true, `${label} v42 owner bytes drifted`);
  return text.replace(current, prior);
}

function projectPolicyV41(text) {
  let projected = text.replace(
    /_and_proposed_proposal_bound_grant_request[^\n]*/,
    '',
  ).replace(
    /\nproposal_bound_grant_request_v1_candidate_contract:\n[\s\S]*?(?=\nchange_intake_orchestration_portable_validation:)/,
    '',
  ).replace(
    /\n  proposal_bound_grant_request_v1_python:\n[\s\S]*?(?=\n  evidence_claim_portable_skill:)/,
    '',
  ).replace(/^  proposal_bound_grant_request_v1_.*\n/gm, '')
    .replace(/^  - ADR-0134\/0135 .*\n/m, '');
  return replaceRegistryVersionV41(projected);
}

function projectActivationV41(text) {
  return replaceRegistryVersionV41(text.split('\n').filter((line) =>
    !line.startsWith('  proposal_bound_grant_request_')).join('\n'));
}

function projectDetectorsV41(text) {
  const block =
    /\n  - id: governance\.proposal_bound_grant_request_v1_candidate\n[\s\S]*$/;
  assert.match(text, block, 'v42 proposal-bound detector block drifted');
  return replaceRegistryVersionV41(text.replace(block, ''));
}

function projectDisciplinesV41(text) {
  let projected = text;
  for (const asset of [
    'docs/contracts/proposal-bound-grant-request-v1.schema.json',
    'docs/contracts/fixtures/proposal-bound-grant-request-v1.json',
    'harness/proposal_bound_grant_request_contract_check.py',
    'docs/adr/ADR-0134-proposal-bound-grant-request-structural-binding-v1.md',
    'docs/adr/ADR-0135-proposal-bound-grant-request-governance-registry-v42.md',
  ]) projected = requireReplace(projected, `, ${asset}`, '', `discipline ${asset}`);
  return replaceRegistryVersionV41(projected);
}

function projectArchitectureV41(text) {
  const block = /# 2026-11-19: ADR-0135 proposal-bound GrantRequest[^\n]*\n(?:#[^\n]*\n){3}/;
  assert.match(text, block, 'v42 architecture budget block drifted');
  return requireReplace(text.replace(block, ''),
    '  max_files: 70       # actual 69 non-test harness/scaffold files + headroom 1',
    '  max_files: 67       # actual 66 non-test harness/scaffold files + headroom 1',
    'v42 architecture budget');
}

function projectAgentContractV41(text) {
  const block = /    "proposal_bound_grant_request_v1_schema": \([\s\S]*?(?=    "governance_contract_skill":)/;
  assert.match(text, block, 'v42 Agent Engineering proposal-bound refs drifted');
  return replaceRegistryVersionV41(text.replace(block, ''));
}

function projectAgentSupportV41(text) {
  let projected = requireReplace(text,
    '        "forge-core/internal/proposalboundgrantrequestcontract",\n', '',
    'Agent Engineering proposal-bound Go inventory');
  projected = requireReplace(projected,
    '        "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract",\n',
    '', 'Agent Engineering proposal-bound Rust inventory');
  return replaceRegistryVersionV41(projected);
}

function projectRegistryContractV41(text) {
  const current =
    '        "catalyst_repository_only_go_and_rust_parity_and_proposed_proposal_"\n'
      + '        "bound_grant_request_v1_structural_binding_candidate_with_source_only_"\n'
      + '        "python_distribution_and_catalyst_repository_only_go_and_rust_parity"';
  const prior = '        "catalyst_repository_only_go_and_rust_parity"';
  let projected = requireReplace(text, current, prior,
    'Registry contract proposal-bound runtime binding').replace(
    '    "proposal_bound_grant_request_v1_candidate_contract",\n',
    '',
  ).replace(
    /    "proposal_bound_grant_request_v1_schema_sha256":\n[\s\S]*?        "docs\/adr\/ADR-0134-proposal-bound-grant-request-structural-binding-v1\.md",\n/,
    '',
  );
  return replaceRegistryVersionV41(projected);
}

function projectGovernanceCheckV41(text) {
  return replaceRegistryVersionV41(text.replace(
    /, proposal_bound_grant_request_candidate as _proposal_candidate/,
    '',
  ).replace(', _proposal_candidate.integration_issues,', ','));
}

function projectDocumentationV41(relative, text) {
  if (relative === '.agent/AGENTS.md') {
    const block = /\nADR-0134\/0135 在 active Registry v42[^\n]*\n$/;
    assert.match(text, block, 'v42 root Agent paragraph drifted');
    return replaceRegistryVersionV41(text.replace(block, ''));
  }
  if (relative === '.agent/engineering/README.md') {
    const block = /\nADR-0134\/0135 advance the active policy to Registry v42[^\n]*\n$/;
    assert.match(text, block, 'v42 engineering README paragraph drifted');
    return replaceRegistryVersionV41(text.replace(block, ''));
  }
  if (relative === 'docs/design/ai-engineering-os/governance-contracts.md') {
    const block = /\n### ADR-0135[^\n]*\n[\s\S]*$/;
    assert.match(text, block, 'v42 governance documentation drifted');
    return replaceRegistryVersionV41(text.replace(block, ''));
  }
  return null;
}

function projectIntegrationTestV41(text) {
  const block = /\n    def test_proposal_binding_drift_reaches_main_governance_aggregator\(self\):\n[\s\S]*?(?=\n    def test_)/;
  assert.match(text, block, 'v42 proposal-bound integration test drifted');
  return replaceRegistryVersionV41(text.replace(block, ''));
}

function projectATSCandidateV41(text) {
  const current =
    '        prefixes = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/",\n'
      + '                    "forge-core/internal/proposalboundgrantrequestcontract/",\n'
      + '                    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/",\n'
      + '                    "harness/scaffold/")';
  const prior =
    '        prefixes = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/", "harness/scaffold/")';
  const projected = requireReplace(text, current, prior,
    'v42 ATS scaffold downstream filter');
  const lines = projected.split('\n').filter((line) =>
    !line.includes('PROPOSAL_BOUND_GRANT_REQUEST')
      && !line.includes('proposal_bound_grant_request')
      && !line.includes('proposalboundgrantrequestcontract'));
  return replaceRegistryVersionV41(lines.join('\n'));
}

function projectATSTestV41(text) {
  const current =
    '        excluded = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/",\n'
      + '                    "forge-core/internal/proposalboundgrantrequestcontract/",\n'
      + '                    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/",\n'
      + '                    "harness/scaffold/")';
  const prior =
    '        excluded = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/", "harness/scaffold/")';
  const projected = requireReplace(
    text, current, prior, 'v42 ATS test scaffold downstream filter');
  const currentMutation =
    'data = copy.deepcopy(self.policy); data["version"] = 41; mutations.append(data)';
  const priorMutation =
    'data = copy.deepcopy(self.policy); data["version"] = 42; mutations.append(data)';
  return replaceRegistryVersionV41(requireReplace(
    projected, currentMutation, priorMutation, 'v42 ATS inverse-version mutation'));
}

export function projectRegistryV41Owner(relative, text) {
  if (relative === POLICY) return projectPolicyV41(text);
  if (relative === '.agent/engineering/activation.yml') return projectActivationV41(text);
  if (relative === '.agent/engineering/detectors.yml') return projectDetectorsV41(text);
  if (relative === '.agent/engineering/disciplines.yml') return projectDisciplinesV41(text);
  if (relative === '.arch/rules.yaml') return projectArchitectureV41(text);
  if (relative === 'harness/agent_engineering/contract.py') return projectAgentContractV41(text);
  if (relative === 'harness/agent_engineering/support.py') return projectAgentSupportV41(text);
  if (relative === 'harness/governance_engineering/registry_contract.py') return projectRegistryContractV41(text);
  if (relative === 'harness/governance_engineering_check.py') return projectGovernanceCheckV41(text);
  if (relative === 'harness/test_governance_engineering_integration.py') return projectIntegrationTestV41(text);
  if (relative === 'harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py') {
    return projectATSCandidateV41(text);
  }
  if (relative === 'harness/governance_engineering/test_authorized_transaction_spec_unsigned_projection_candidate.py') {
    return projectATSTestV41(text);
  }
  const documentation = projectDocumentationV41(relative, text);
  if (documentation !== null) return documentation;
  return replaceRegistryVersionV41(text);
}

export function seedRegistryV41Projection(target) {
  const policyPath = join(target, POLICY);
  if (sha256(readFileSync(policyPath)) === REGISTRY_V41_POLICY_SHA256) return;
  seedRegistryV42Projection(target);
  const statePath = join(target, SCAFFOLD_STATE_FILE);
  const state = JSON.parse(readFileSync(statePath, 'utf8'));
  const added = new Set(REGISTRY_V42_ADDED_FILES);
  writeFileSync(statePath, renderScaffoldState(
    state.copied.filter((relative) => !added.has(relative))));
  for (const relative of REGISTRY_V42_ADDED_FILES) {
    rmSync(join(target, relative), { force: true });
  }
  rmdirSync(join(target, PACKAGE));
  for (const relative of REGISTRY_V42_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    const before = readFileSync(path, 'utf8');
    const after = projectRegistryV41Owner(relative, before);
    assert.notEqual(after, before, `v42 owner did not project to v41: ${relative}`);
    writeFileSync(path, after);
  }
}

export function assertRegistryV41Projection(target, sourceRoot) {
  assert.equal(REGISTRY_V42_ADDED_FILES.length, 16,
    'Registry v42 added ownership must remain exact16');
  assert.equal(REGISTRY_V42_SHARED_OWNER_FILES.length, 45,
    'Registry v42 shared owner closure must remain exact45');
  assert.deepEqual(discoveredRegistryV42OwnerFiles(sourceRoot).sort(),
    [...REGISTRY_V42_SHARED_OWNER_FILES].sort(),
  'Registry v42 owner inventory must remain explicit and closed');
  for (const relative of REGISTRY_V42_ADDED_FILES) assert.equal(
    existsSync(join(target, relative)), false,
    `v41 projection must not contain added path ${relative}`);
  const state = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.equal(state.version, 1, 'v41 projection must retain ledger v1');
  assert.equal(state.copied.some((relative) =>
    REGISTRY_V42_ADDED_FILES.includes(relative)), false,
  'v41 ledger must not claim a v42 added path');
  for (const relative of REGISTRY_V42_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    assert.equal(sha256(readFileSync(path)), REGISTRY_V41_OWNER_SHA256[relative],
      `frozen Registry v41 owner bytes drifted: ${relative}`);
    const info = lstatSync(path);
    assert.equal(info.isFile(), true, `v41 owner must remain regular: ${relative}`);
    assert.equal(info.mode & 0o777,
      lstatSync(join(sourceRoot, relative)).mode & 0o777,
    `v41 owner mode drifted: ${relative}`);
    assert.equal(info.nlink, 1, `v41 owner link count drifted: ${relative}`);
  }
  const residual = REGISTRY_V42_SHARED_OWNER_FILES.filter((relative) =>
    relative !== '.arch/rules.yaml'
      && hasV42Surface(readFileSync(join(target, relative), 'utf8')));
  assert.deepEqual(residual, [], 'v41 projection must contain no v42 owner surface');
}
