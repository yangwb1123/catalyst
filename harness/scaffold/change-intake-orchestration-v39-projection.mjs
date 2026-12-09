// Test-only inverse projection of current Registry v40 into frozen Registry v39;
// proves ownership of every changed shared byte and new exact22 path.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { existsSync, lstatSync, readFileSync, rmSync, rmdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES } from './change-intake-orchestration-copy-fragment.mjs';
import { assertRegistryV40Projection, projectRegistryV40Owner,
  REGISTRY_V41_ADDED_FILES, REGISTRY_V41_SHARED_OWNER_FILES,
  seedRegistryV40Projection } from './authorized-transaction-spec-unsigned-projection-v40-projection.mjs';
import { projectRegistryV41Owner, REGISTRY_V42_ADDED_FILES, REGISTRY_V42_SHARED_OWNER_FILES } from './proposal-bound-grant-request-v41-projection.mjs';
import { projectRegistryV42Owner, REGISTRY_V43_ADDED_FILES, REGISTRY_V43_SHARED_OWNER_FILES } from './grant-request-set-v42-projection.mjs';
import { renderScaffoldState, SCAFFOLD_STATE_FILE } from './forge-init.mjs';
import { registryV43SourceProjection } from './planning-capability-owner-graph-snapshot-v43-projection.mjs';
const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const ADAPTER = join('.agent', 'skills', 'change-intake-orchestration.md');
const PACKAGE_ROOT = join('skills', 'change-intake-orchestration');
export const REGISTRY_V39_POLICY_SHA256 = 'bdd9034e83572ae0cb269a9de918df2021025580b7382b8825571335af6d1bac';
const REGISTRY_V40_POLICY_SHA256 = '042e0c4b112cea6a0bc88bb49521d739efdd002243b6bc21b9b5bec67866181b';
const REGISTRY_V39_ROUTE_INCLUSION_SHA256 = 'ad2bab6f4ce95f37875f86ba9c547442c723b5688ad4922df395a8667c064d85';
const REGISTRY_V40_ROUTE_INCLUSION_SHA256 = 'ff3794e9b7f3ce33cdf2a4154caa44ff99b91c0347d069ecb68662d2b1a3a144';
export const REGISTRY_V40_ADDED_FILES = [
  ...CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES,
  ADAPTER,
];
export const REGISTRY_V40_SHARED_OWNER_FILES = [
  '.agent/engineering/README.md',
  '.agent/engineering/activation.yml',
  '.agent/engineering/context-routes.yml',
  '.agent/engineering/detectors.yml',
  '.agent/engineering/disciplines.yml',
  '.agent/engineering/governance-contracts.yml',
  '.arch/rules.yaml',
  'docs/design/ai-engineering-os/governance-contracts.md',
  'harness/agent_engineering/contract.py',
  'harness/agent_engineering/support.py',
  'harness/evolve_locator_observation_producer/test_governance.py',
  'harness/governance_engineering/authenticated_adr_approval_candidate.py',
  'harness/governance_engineering/authenticated_adr_lifecycle_authority_evidence.py',
  'harness/governance_engineering/authenticated_adr_lifecycle_candidate.py',
  'harness/governance_engineering/decision_capsule_structural_replay_candidate.py',
  'harness/governance_engineering/kernel_decision_reference_candidate.py',
  'harness/governance_engineering/kernel_operational_reference_candidate.py',
  'harness/governance_engineering/legacy_governance_read_import_candidate.py',
  'harness/governance_engineering/registry_contract.py',
  'harness/governance_engineering/test_adr_governance_portable.py',
  'harness/governance_engineering/test_authenticated_adr_approval_candidate.py',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_authority_evidence.py',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_candidate.py',
  'harness/governance_engineering/test_change_impact_cost_risk_portable.py',
  'harness/governance_engineering/test_context_package.py',
  'harness/governance_engineering/test_decision_capsule_structural_replay_candidate.py',
  'harness/governance_engineering/test_evidence_claim_portable.py',
  'harness/governance_engineering/test_go_package_dependency_graph_observation_producer.py',
  'harness/governance_engineering/test_kernel_decision_reference_candidate.py',
  'harness/governance_engineering/test_kernel_operational_reference_candidate.py',
  'harness/governance_engineering/test_knowledge_graph_curation_portable.py',
  'harness/governance_engineering/test_knowledge_update_proposal.py',
  'harness/governance_engineering/test_legacy_governance_read_import_candidate.py',
  'harness/governance_engineering/test_policy_authority_portable.py',
  'harness/governance_engineering/test_work_intent_candidate.py',
  'harness/governance_engineering/work_intent_candidate.py',
  'harness/governance_engineering_check.py',
  'harness/test_governance_engineering_integration.py',
  'harness/test_governance_evolve_locator_integration.py',
  'harness/test_governance_local_command_observation_producer_integration.py',
  'harness/test_local_go_package_impact_prescan_registry.py',
];
const REGISTRY_V39_OWNER_SHA256 = Object.freeze({
  '.agent/engineering/README.md': '68438c1184434394f1a0f1c63340fb34c2b9a59f085eb0a1784851ad69dbefb9',
  '.agent/engineering/activation.yml': 'ca5b075a120d898f029d89d96fe1925370f8367e692dece2a4cb5a38ee45ea73',
  '.agent/engineering/context-routes.yml': 'e8aa48c2c5bf27998d2bef4aa878a4f65ee86ebd928e3c9fcdd3acc2fcf4f983',
  '.agent/engineering/detectors.yml': '4a35ad1b2f4f1d8c9003455380cdb43908fd501aa66601a0cc2cd25830eb9c42',
  '.agent/engineering/disciplines.yml': '32a788315df0924a97df6b525be22a20b0e54a9ee45a31bdb876c562222e8b61',
  '.agent/engineering/governance-contracts.yml': REGISTRY_V39_POLICY_SHA256,
  '.arch/rules.yaml': '9c2bf93d09160bfb1967ef5a6a34f7e860311f0b841821c38cc49fdbe33b4231',
  'docs/design/ai-engineering-os/governance-contracts.md': 'e6a64ba362d59b01da75f953cdbbc0d1ea90d128a93ee25f64f6592ee0e0d2d0',
  'harness/agent_engineering/contract.py': '4de9c9bff3495b34d36cdf5a6b90eae7270eea47400c8781576810848b259b61',
  'harness/agent_engineering/support.py': 'eea395b39144f06e997bdaee01ca33b20c65acb9dcbf76c8ef5e8e41b6d4b203',
  'harness/evolve_locator_observation_producer/test_governance.py': 'd07261df0207cb5edc50421397cbdb6e900e2f1f64e77bef48a7b6bd063c2fe3',
  'harness/governance_engineering/authenticated_adr_approval_candidate.py': 'ca9fd39367265a4214c1366fbdfb44e30a90b50c7f85e721dd24e40ae2ea2dba',
  'harness/governance_engineering/authenticated_adr_lifecycle_authority_evidence.py': '1d2bdd0db8c174cea5f06c19e45449530a7fde6bf1df536ee694d6e345af3a8f',
  'harness/governance_engineering/authenticated_adr_lifecycle_candidate.py': '55a29a12a647e127a63e0f69354a70fe134e3a5a9f68995eec6e9a5871dab6f4',
  'harness/governance_engineering/decision_capsule_structural_replay_candidate.py': '0897c1e0e6019a010fb11b3422f807eafaf58379acfc60ef5cf164c73080dbc1',
  'harness/governance_engineering/kernel_decision_reference_candidate.py': '0c4c864835664002913864c9b55329fb129c2ccf90e72afb0659488078192091',
  'harness/governance_engineering/kernel_operational_reference_candidate.py': '1a729a2eb18a4742a8fb8e45f4f17981d9fc26f156bc0f388498c41604bf5836',
  'harness/governance_engineering/legacy_governance_read_import_candidate.py': 'a109bde114c96a1095ca80078399949d7139bfc01be80ee7b01d30ef97cd5f76',
  'harness/governance_engineering/registry_contract.py': '4b63535ae10bce3ff54b6c20edb599945276d71c4f298d33b9be46223c14a6e1',
  'harness/governance_engineering/test_adr_governance_portable.py': 'f943fc18d083da69b343fcb5026d7f5422487ca2baca50258db791214b024a9b',
  'harness/governance_engineering/test_authenticated_adr_approval_candidate.py': '4e6299cb2297aff39ab813229fa5ce654ac7e2960ba195dc775cd977348594ea',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_authority_evidence.py': '945733b357d4ddee35612a06d59407436f655b0afb6bb6bfe03aad311b51a210',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_candidate.py': 'e5b3649e3f9facba83a4f10e2c1b13a1e5a320a9b5498bda6d4fdb1d3807e3f3',
  'harness/governance_engineering/test_change_impact_cost_risk_portable.py': 'da69c996f6c6a944b2139f2a7e19c18ad3be3f5a7f7b1fa7890f2be538b3bacd',
  'harness/governance_engineering/test_context_package.py': '7eac70f89442c5ed85453632cbd02abe7a96c0df1f2777ed30261ec577458592',
  'harness/governance_engineering/test_decision_capsule_structural_replay_candidate.py': 'e190200624a240acc053ef953cddfefb5797209b4acd485edd4bce95ed2673d0',
  'harness/governance_engineering/test_evidence_claim_portable.py': '02efe08996fff41bc13bfcc7f21cbe911cf4ed7c4f77d23385a38698071d1c2b',
  'harness/governance_engineering/test_go_package_dependency_graph_observation_producer.py': 'b246a70ee0c7b949cfd1a387f83ec8353c33cad11faadf7d8208a9d40f6c572d',
  'harness/governance_engineering/test_kernel_decision_reference_candidate.py': '936c18483b6b0f97c19c4d448f20a42fd30ac2f8fd50ed65eae7d5b92e57592a',
  'harness/governance_engineering/test_kernel_operational_reference_candidate.py': '88224e9fa308d34fc36d0d7da51604d98221c1f9d1ce69421080d3eebf6f0f96',
  'harness/governance_engineering/test_knowledge_graph_curation_portable.py': 'cdc9a01a723cdb802254a430bbb2d01488c45bbd04fdf54566622335c7a21720',
  'harness/governance_engineering/test_knowledge_update_proposal.py': 'bd0a07c677faaf7d0333cd4a28311099e38d13a2eb82d671b563dc00fb92a7fd',
  'harness/governance_engineering/test_legacy_governance_read_import_candidate.py': '92fb11f3775b7edf24ad9e2d5ac1612d12ab402877f2ab143974b8019a9e7ea8',
  'harness/governance_engineering/test_policy_authority_portable.py': '1eeed1674bdb6292c7a50be6665be4564faf6c70de965b27d2e2ac9d6be5803e',
  'harness/governance_engineering/test_work_intent_candidate.py': 'c1ad40d1cb9189cd0033006fa748d98a4dccdfbdc5b03558a057f502ab394e58',
  'harness/governance_engineering/work_intent_candidate.py': 'a84f92fe11b2561542c28bdd6e946597a288d88258ab3b79f92b299de2ebe16a',
  'harness/governance_engineering_check.py': 'da53b0383b4368239dd43c47806e6e5308dcb5f5afc5d897cee166ced96fabb0',
  'harness/test_governance_engineering_integration.py': '8ca59f53607b9bfb8a6972de376ff8b8d2fcaeab650677e601e73ca399b8fa29',
  'harness/test_governance_evolve_locator_integration.py': '92bfc16a8f0b7817f6af9709abb5f8bf1e646ad3e336168cd61e7e04e159a13e',
  'harness/test_governance_local_command_observation_producer_integration.py': '3206f56eaa6289f5ed83920d2d0efb99b38c8249657030a10e117bd12df1b5b7',
  'harness/test_local_go_package_impact_prescan_registry.py': '464f9f3b61a4083e773f340c7175868158924bb977952a26acd16ad88a7ac185',
});
const V40_MARKERS = ['change_intake_orchestration_portable', 'ADR-0131',
  'Registry v40', 'registry-v40', 'is_v40'];
function sha256(bytes) { return createHash('sha256').update(bytes).digest('hex'); }
function hasV40Surface(text) {
  return V40_MARKERS.some((marker) => text.includes(marker))
    || /(?:version[^\n]{0,40}\b40\b|\b40\b[^\n]{0,40}version)/i.test(text);
}
export function discoveredRegistryV40OwnerFiles(sourceRoot) {
  const source = registryV43SourceProjection(sourceRoot);
  const policy = source.read(POLICY);
  const sourceIsV43 = /^version: 43$/m.test(policy);
  const sourceIsV42 = sourceIsV43 || /^version: 42$/m.test(policy);
  const added = new Set([...REGISTRY_V40_ADDED_FILES, ...REGISTRY_V41_ADDED_FILES,
    ...(sourceIsV42 ? REGISTRY_V42_ADDED_FILES : []),
    ...(sourceIsV43 ? REGISTRY_V43_ADDED_FILES : [])]);
  return source.files.filter((relative) => (
    !added.has(relative)
    && (hasV40Surface(REGISTRY_V41_SHARED_OWNER_FILES.includes(relative)
      ? projectRegistryV40Owner(relative,
        projectSourceV41Owner(source, relative, sourceIsV42, sourceIsV43))
      : source.read(relative))
      || (relative === '.agent/engineering/context-routes.yml'
        && source.read(relative)
          .includes('.agent/skills/change-intake-orchestration.md'))
      || (relative === '.agent/engineering/disciplines.yml'
        && source.read(relative)
          .includes('skills/change-intake-orchestration'))
      || (relative === 'harness/agent_engineering/support.py'
        && source.read(relative)
          .includes('"skills/change-intake-orchestration"')))
  ));
}
function projectSourceV41Owner(source, relative, sourceIsV42, sourceIsV43) {
  let text = source.read(relative);
  if (sourceIsV43 && REGISTRY_V43_SHARED_OWNER_FILES.includes(relative)) {
    text = projectRegistryV42Owner(relative, text);
  }
  return sourceIsV42 && REGISTRY_V42_SHARED_OWNER_FILES.includes(relative)
    ? projectRegistryV41Owner(relative, text) : text;
}
function replaceRegistryVersionV39(text) {
  assert.match(REGISTRY_V40_POLICY_SHA256, /^[0-9a-f]{64}$/,
    'Registry v40 policy pin must be frozen before inverse projection');
  return text.replaceAll(REGISTRY_V40_POLICY_SHA256, REGISTRY_V39_POLICY_SHA256)
    .replaceAll(REGISTRY_V40_ROUTE_INCLUSION_SHA256,
      REGISTRY_V39_ROUTE_INCLUSION_SHA256)
    .replaceAll('is_v40', 'is_v39')
    .replaceAll('Registry v40', 'Registry v39')
    .replaceAll('registry-v40', 'registry-v39')
    .replaceAll('version: 40\n', 'version: 39\n')
    .replaceAll('"version": 40', '"version": 39')
    .replaceAll('data.get("version") != 40', 'data.get("version") != 39')
    .replaceAll('data["version"], 40', 'data["version"], 39')
    .replaceAll('policy["version"], 40', 'policy["version"], 39')
    .replaceAll('self.policy["version"], 40', 'self.policy["version"], 39')
    .replaceAll('40, self.policy["version"]', '39, self.policy["version"]')
    .replaceAll('canonical v40 value', 'canonical v39 value');
}
function requireReplace(text, current, prior, label) {
  assert.equal(text.includes(current), true, `${label} v40 owner bytes drifted`);
  return text.replace(current, prior);
}
function projectPolicyV39(text) {
  let projected = requireReplace(text,
    '_and_portable_change_intake_orchestration_exact_work_intent_v1_validation_skill',
    '', 'Registry runtime binding');
  projected = projected.replace(
    /\nchange_intake_orchestration_portable_validation:\n[\s\S]*?(?=\ncanonical_refs:)/,
    '',
  );
  projected = projected.replace(
    /\n  change_intake_orchestration_portable_skill:\n    ref: skills\/change-intake-orchestration\n    projection: [^\n]+\n/,
    '\n',
  ).replace(/^  change_intake_orchestration_[^\n]+\n/gm, '')
    .replace(/^  - Portable Change Intake Orchestration[^\n]+\n/m, '');
  return replaceRegistryVersionV39(projected);
}
function projectActivationV39(text) {
  return replaceRegistryVersionV39(text.split('\n').filter((line) =>
    !line.startsWith('  change_intake_orchestration_')).join('\n'));
}
function projectRoutesV39(text) {
  return text.split('\n').filter((line) =>
    !line.includes('ref: .agent/skills/change-intake-orchestration.md'))
    .join('\n');
}
function projectDetectorsV39(text) {
  const block = /\n  - id: governance\.change_intake_orchestration_portable_package\n[\s\S]*?(?=\n  - id:)/;
  assert.match(text, block, 'v40 Change Intake detector block drifted');
  return replaceRegistryVersionV39(text.replace(block, ''));
}
function projectDisciplinesV39(text) {
  return text.replaceAll(', skills/change-intake-orchestration/SKILL.md', '')
    .replaceAll(', .agent/skills/change-intake-orchestration.md', '')
    .replaceAll(', skills/change-intake-orchestration', '');
}
function projectAgentContractV39(text) {
  const block =
    '    "change_intake_orchestration_skill": ".agent/skills/change-intake-orchestration.md",\n'
    + '    "change_intake_orchestration_portable_skill": (\n'
    + '        "skills/change-intake-orchestration/SKILL.md"\n'
    + '    ),\n'
    + '    "change_intake_orchestration_package_manifest": (\n'
    + '        "skills/change-intake-orchestration/references/package-manifest.json"\n'
    + '    ),\n'
    + '    "change_intake_orchestration_portable_decision": (\n'
    + '        "docs/adr/ADR-0131-portable-change-intake-work-intent-validation-skill.md"\n'
    + '    ),\n';
  return requireReplace(text, block, '', 'Agent Engineering extension refs');
}
function projectAgentSupportV39(text) {
  return requireReplace(text,
    '        "skills/change-impact-cost-risk", "skills/change-intake-orchestration",\n',
    '        "skills/change-impact-cost-risk",\n',
    'Agent Engineering temp-repository Change Intake inventory');
}

function projectRegistryContractV39(text) {
  const current =
    '        "catalyst_repository_only_go_and_rust_parity_and_portable_change_"\n'
    + '        "intake_orchestration_exact_work_intent_v1_validation_skill"\n';
  const prior = '        "catalyst_repository_only_go_and_rust_parity"\n';
  let projected = requireReplace(text, current, prior, 'Registry contract binding');
  projected = projected.replace(
    '    "change_intake_orchestration_portable_validation",\n', '',
  ).replace(
    '    "change_intake_orchestration_package_manifest_sha256":\n'
      + '        "skills/change-intake-orchestration/references/package-manifest.json",\n',
    '',
  );
  return replaceRegistryVersionV39(projected);
}

function projectGovernanceCheckV39(text) {
  const imports = 'from governance_engineering import change_impact_cost_risk_portable as _impact_portable, change_intake_orchestration_portable as _intake_portable\n';
  const priorImports = 'from governance_engineering.change_impact_cost_risk_portable import integration_issues as _impact_portable_issues\n';
  const dispatch = '    issues.extend(_impact_portable.integration_issues(\n'
    + '        data, path, repo_root, agent_root) + _intake_portable.integration_issues(data, path, repo_root, agent_root))\n';
  const priorDispatch = '    issues.extend(_impact_portable_issues(\n'
    + '        data, path, repo_root, agent_root))\n';
  return replaceRegistryVersionV39(
    requireReplace(requireReplace(text, imports, priorImports, 'governance aggregator import'),
      dispatch, priorDispatch, 'governance aggregator dispatch'),
  );
}

function projectWorkIntentCandidateV39(text) {
  let projected = requireReplace(text, 'import hashlib\nimport json\n',
    'import hashlib\nimport json\nimport re\n', 'WorkIntent documentation import');
  const current =
    '    required = ("- [x] WorkIntent v1 Proposed candidate evidence",\n'
    + '                "- [ ] 按 `implementation_wave` 逐 package 实现 Skill",\n'
    + '                "parent 的完整 intake/orchestration 与其余 30 个 package items 保持开放",\n'
    + '                "不关闭 G0")\n'
    + '    issues.extend(f"{roadmap}: missing candidate/open marker {marker!r}"\n'
    + '                  for marker in required if marker not in roadmap_text)\n'
    + '    entries = [line for line in roadmap_text.splitlines()\n'
    + '               if "`change-intake-orchestration` 窄切片" in line]\n'
    + '    required_slice = ("closed 18-file Skill", "Registry v40 scope-neutral governance",\n'
    + '                      "parent 的完整 intake/orchestration")\n'
    + '    if (len(entries) != 1 or not entries[0].lstrip().startswith("- [x]") or\n'
    + '            any(marker not in entries[0] for marker in required_slice)):\n'
    + '        issues.append(\n'
    + '            f"{roadmap}: portable Change Intake must remain one exact completed narrow slice")\n';
  const prior =
    '    required = ("- [x] WorkIntent v1 Proposed candidate evidence",\n'
    + '                "- [ ] 按 `implementation_wave` 逐 package 实现 Skill",\n'
    + '                "parent 与其余 31 个 package items 保持开放", "不关闭 G0")\n'
    + '    issues.extend(f"{roadmap}: missing candidate/open marker {marker!r}"\n'
    + '                  for marker in required if marker not in roadmap_text)\n'
    + '    if re.search(r"^\\s*- \\[x\\].*change-intake-orchestration", roadmap_text, re.MULTILINE):\n'
    + '        issues.append(f"{roadmap}: change-intake-orchestration cannot be checked")\n';
  projected = requireReplace(projected, current, prior,
    'WorkIntent v39 roadmap-open invariant');
  return replaceRegistryVersionV39(projected);
}

function projectWorkIntentCandidateTestV39(text) {
  const current =
    '    def test_docs_preserve_candidate_and_close_only_portable_narrow_slice(self):\n'
    + '        self.assertEqual(documentation_issues(self.repo), [])\n'
    + '        roadmap = _source_roadmap(self.repo)\n'
    + '        if roadmap is None:\n'
    + '            self.skipTest("Catalyst-only roadmap is absent from generated trees")\n'
    + '        self.assertIn("- [x] WorkIntent v1 Proposed candidate evidence", roadmap)\n'
    + '        self.assertRegex(\n'
    + '            roadmap, r"(?m)^\\s*- \\[x\\] `change-intake-orchestration` 窄切片：")\n'
    + '        self.assertIn(\n'
    + '            "parent 的完整 intake/orchestration 与其余 30 个 package items 保持开放",\n'
    + '            roadmap)\n'
    + '        root = self._temporary_repo()\n'
    + '        roadmap_path = root / "docs/design/ai-engineering-os/implementation-roadmap.md"\n'
    + '        roadmap_path.write_text(roadmap_path.read_text(encoding="utf-8").replace(\n'
    + '            "- [x] `change-intake-orchestration` 窄切片：",\n'
    + '            "- [ ] `change-intake-orchestration` 窄切片："), encoding="utf-8")\n'
    + '        self.assertTrue(any("one exact completed narrow slice" in issue\n'
    + '                            for issue in documentation_issues(root)))\n';
  const prior =
    '    def test_docs_close_only_wave_zero_candidate_evidence(self):\n'
    + '        self.assertEqual(documentation_issues(self.repo), [])\n'
    + '        roadmap = _source_roadmap(self.repo)\n'
    + '        if roadmap is None:\n'
    + '            self.skipTest("Catalyst-only roadmap is absent from generated trees")\n'
    + '        self.assertIn("- [x] WorkIntent v1 Proposed candidate evidence", roadmap)\n'
    + '        self.assertNotRegex(roadmap,\n'
    + '                            r"(?m)^\\s*- \\[x\\].*change-intake-orchestration")\n'
    + '        self.assertIn("parent 与其余 31 个 package items 保持开放", roadmap)\n';
  return replaceRegistryVersionV39(requireReplace(text, current, prior,
    'WorkIntent v39 documentation test'));
}

function projectAuthenticatedApprovalTestV39(text) {
  const marker =
    '            self.assertTrue(any(line.lstrip().startswith("- [ ]") and marker in line\n'
    + '                                for line in roadmap.splitlines()), marker)\n';
  return replaceRegistryVersionV39(requireReplace(text, marker,
    marker
    + '        self.assertNotRegex(roadmap, r"(?m)^\\s*- \\[x\\].*change-intake-orchestration")\n',
  'authenticated approval v39 open-roadmap assertion'));
}

function projectGovernanceIntegrationTestV39(text) {
  const block =
    '    def test_change_intake_vendor_drift_reaches_main_governance_aggregator(self):\n'
    + '        path = (self.repo / "skills/change-intake-orchestration/scripts/_vendor/"\n'
    + '                "work_intent_contract/record.py")\n'
    + '        path.write_bytes(path.read_bytes() + b"\\n")\n'
    + '        issues = self.issues()\n'
    + '        self.assertTrue(any("vendored WorkIntent leaf drifted" in issue\n'
    + '                            for issue in issues), issues)\n';
  return replaceRegistryVersionV39(requireReplace(text, block, '',
    'governance aggregator Change Intake integration test'));
}

function projectDocumentationV39(relative, text) {
  if (relative === '.agent/engineering/README.md') {
    const block = /\nADR-0131 advances the current policy to Registry v40[^\n]*\n$/;
    assert.match(text, block, 'v40 Agent Engineering README paragraph drifted');
    return text.replace(block, '');
  }
  if (relative === 'docs/design/ai-engineering-os/governance-contracts.md') {
    const block = /\n### ADR-0131 Portable Change Intake WorkIntent Validation Governance\n[\s\S]*$/;
    assert.match(text, block, 'v40 ADR-0131 governance documentation drifted');
    return text.replace(block, '');
  }
  return null;
}

const ARCHITECTURE_V40_BLOCK =
  '# 2026-11-18: ADR-0131 portable Change Intake distribution adds its copy\n'
  + '#              fragment, verifier and Registry-v39 inverse projector. The scanner\n'
  + '#              measures harness/scaffold at 63 non-test files, so max_files\n'
  + '#              60 → 64 restores one-file headroom.\n';

function projectArchitectureV39(text) {
  assert.equal(text.includes(ARCHITECTURE_V40_BLOCK), true,
    'v40 architecture owner block drifted');
  return text.replace(ARCHITECTURE_V40_BLOCK, '').replace(
    '  max_files: 64       # actual 63 non-test harness/scaffold files + headroom 1',
    '  max_files: 60       # actual 59 non-test harness/scaffold files + headroom 1',
  );
}

export function projectRegistryV39Owner(relative, text) {
  if (relative === POLICY) return projectPolicyV39(text);
  if (relative === '.agent/engineering/activation.yml') {
    return projectActivationV39(text);
  }
  if (relative === '.agent/engineering/context-routes.yml') {
    return projectRoutesV39(text);
  }
  if (relative === '.agent/engineering/detectors.yml') {
    return projectDetectorsV39(text);
  }
  if (relative === '.agent/engineering/disciplines.yml') {
    return projectDisciplinesV39(text);
  }
  if (relative === 'harness/agent_engineering/contract.py') {
    return projectAgentContractV39(text);
  }
  if (relative === 'harness/agent_engineering/support.py') {
    return projectAgentSupportV39(text);
  }
  if (relative === 'harness/governance_engineering/registry_contract.py') {
    return projectRegistryContractV39(text);
  }
  if (relative === 'harness/governance_engineering_check.py') {
    return projectGovernanceCheckV39(text);
  }
  if (relative === 'harness/governance_engineering/work_intent_candidate.py') {
    return projectWorkIntentCandidateV39(text);
  }
  if (relative === 'harness/governance_engineering/test_work_intent_candidate.py') {
    return projectWorkIntentCandidateTestV39(text);
  }
  if (relative
      === 'harness/governance_engineering/test_authenticated_adr_approval_candidate.py') {
    return projectAuthenticatedApprovalTestV39(text);
  }
  if (relative === 'harness/test_governance_engineering_integration.py') {
    return projectGovernanceIntegrationTestV39(text);
  }
  if (relative === '.arch/rules.yaml') return projectArchitectureV39(text);
  const documentation = projectDocumentationV39(relative, text);
  if (documentation !== null) return documentation;
  return replaceRegistryVersionV39(text);
}

function packageDirectories() {
  const parents = new Set();
  for (const relative of CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES) {
    if (!relative.startsWith(`${PACKAGE_ROOT}/`)) continue;
    let parent = dirname(relative);
    while (parent.startsWith(PACKAGE_ROOT)) {
      parents.add(parent);
      if (parent === PACKAGE_ROOT) break;
      parent = dirname(parent);
    }
  }
  return [...parents].sort((left, right) => right.length - left.length);
}

export function seedRegistryV39Projection(target) {
  const policyPath = join(target, POLICY);
  if (sha256(readFileSync(policyPath)) === REGISTRY_V39_POLICY_SHA256) return;
  seedRegistryV40Projection(target);
  assertRegistryV40Projection(target, SOURCE_ROOT);
  const statePath = join(target, SCAFFOLD_STATE_FILE);
  const state = JSON.parse(readFileSync(statePath, 'utf8'));
  const added = new Set(REGISTRY_V40_ADDED_FILES);
  writeFileSync(statePath, renderScaffoldState(
    state.copied.filter((relative) => !added.has(relative))));
  for (const relative of REGISTRY_V40_ADDED_FILES) {
    rmSync(join(target, relative), { force: true });
  }
  for (const relative of packageDirectories()) rmdirSync(join(target, relative));
  for (const relative of REGISTRY_V40_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    const before = readFileSync(path, 'utf8');
    const after = projectRegistryV39Owner(relative, before);
    assert.notEqual(after, before, `v40 owner did not project to v39: ${relative}`);
    writeFileSync(path, after);
  }
}

export function assertRegistryV39Projection(target, sourceRoot = SOURCE_ROOT) {
  assert.equal(REGISTRY_V40_ADDED_FILES.length, 22,
    'Registry v40 added ownership must remain exact22');
  assert.equal(new Set(REGISTRY_V40_ADDED_FILES).size, 22,
    'Registry v40 exact22 paths must remain unique');
  assert.deepEqual(discoveredRegistryV40OwnerFiles(sourceRoot),
    REGISTRY_V40_SHARED_OWNER_FILES,
    'Registry v40 owner inventory must remain explicit and closed');
  assert.deepEqual(Object.keys(REGISTRY_V39_OWNER_SHA256).sort(),
    [...REGISTRY_V40_SHARED_OWNER_FILES].sort(),
  'frozen Registry v39 owner manifest must cover every shared owner');
  for (const relative of REGISTRY_V40_ADDED_FILES) assert.equal(
    existsSync(join(target, relative)), false,
    `v39 projection must not contain added path ${relative}`,
  );
  assert.equal(sha256(readFileSync(join(target, POLICY))),
    REGISTRY_V39_POLICY_SHA256,
  'v39 policy must exactly reproduce frozen Registry v39 bytes');
  const state = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.equal(state.version, 1, 'v39 projection must retain scaffold ledger v1');
  assert.equal(state.copied.some((relative) =>
    REGISTRY_V40_ADDED_FILES.includes(relative)), false,
  'v39 ledger must not claim any v40 added path');
  for (const relative of REGISTRY_V40_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    assert.equal(sha256(readFileSync(path)), REGISTRY_V39_OWNER_SHA256[relative],
      `frozen Registry v39 owner bytes drifted: ${relative}`);
    const info = lstatSync(path);
    assert.equal(info.isFile(), true, `v39 owner must remain regular: ${relative}`);
    assert.equal(info.mode & 0o777,
      lstatSync(join(sourceRoot, relative)).mode & 0o777,
    `v39 owner mode drifted: ${relative}`);
    assert.equal(info.nlink, 1, `v39 owner link count drifted: ${relative}`);
  }
  const residual = REGISTRY_V40_SHARED_OWNER_FILES.filter((relative) =>
    relative !== '.arch/rules.yaml'
    && hasV40Surface(readFileSync(join(target, relative), 'utf8')));
  assert.deepEqual(residual, [], 'v39 projection must contain no v40 owner surface');
}
