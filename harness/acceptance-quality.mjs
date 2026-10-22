// ForgeOS acceptance — adapter-backed QUALITY probes (lint + coverage).
//
// Split out of acceptance.mjs alongside the kernel: the lint and coverage
// criteria form one cohesive family (both upgrade a STATIC N/A into an
// executable, framework-backed criterion by reading harness/adapters/<lang>.yml,
// probing whether the tool is INSTALLED, and only then shelling it — with the
// same honesty/fail-safe contract). Grouping them here drops acceptance.mjs's
// responsibility density and lifts it off the 500-line cap.
//
// Dependency direction (acyclic): this module imports DOWN from the kernel
// (run/result/splitCmd/PASS/FAIL/NA/ROOT) and from adapters.mjs (the declarative
// command maps + their pure judges) — never from acceptance.mjs, which imports
// these probes. Behaviour is byte-for-byte identical to the pre-split code.
import { lstatSync, readFileSync, readdirSync } from 'node:fs';
import { extname, join, relative } from 'node:path';
import { PASS, FAIL, NA, ROOT, run, result, splitCmd } from './acceptance-kernel.mjs';
import { runPreservingCoverageArtifacts } from './acceptance/coverage-lock.mjs';
import {
  detectLanguages,
  loadAdapter,
  loadAdapterDocument,
  lintBinary,
  coverageBinary,
  judgeCoverage,
  resolveCoverageThreshold,
  versionProbeArgs,
  coverageArtifacts,
} from './adapters.mjs';
import {
  assertCoveragePathParents,
  readCoverageReportPercent,
  resolveCoverageLayout,
} from './adapters/coverage-report.mjs';
import {
  PROJECT_LINT_LANGS,
  probeProjectOperations,
} from './adapters/project.mjs';

// lint == clean  <-  per-language linters from harness/adapters/<lang>.yml.
// This upgrades lint from a STATIC N/A (the adapters used to be pure
// declarations with no consumer) to an executable, framework-backed criterion:
// detect the project's languages, load each adapter's lint command, and — only
// when that linter is actually INSTALLED — shell it out.
//
// HONESTY + FAIL-SAFE (the whole point): a missing linter is NOT a failure and
// NOT a faked pass. Each contributing helper returns one of:
//   PASS  — linter installed AND the lint command exited 0 (a real clean run);
//   FAIL  — linter installed AND it reported real lint violations;
//   N-A   — linter NOT installed, OR installed but unconfigured for this project
//           (e.g. eslint with no eslintrc: it can't run, so its result is not a
//           verdict on the code). N/A is the honest outcome, never a FAIL.
// The criterion is N/A if ANY detected language is N/A: a working tool in one
// ecosystem must not hide a missing/unconfigured tool in another. Install and
// configure every detected linter to make the aggregate a real PASS/FAIL verdict.

// linterInstalled: true iff `<bin> --version` exits 0. The cheap, side-effect-
// free probe for "is this tool on PATH" before running the heavier lint command.
function linterInstalled(bin, root, exec) {
  return exec(bin, ['--version'], {}, root).ok;
}

// unconfigured: did the lint command fail because the linter could not actually
// RUN (no project config), as opposed to finding real violations? Such a result
// is not a verdict on the code, so we map it to N/A rather than FAIL. Detected
// generically from the tool's own "couldn't find a configuration" wording (and
// eslint's exit-2 "fatal/config" code, distinct from its exit-1 "found lint
// errors"). Conservative: only the clear can't-run signals match here.
export function unconfigured(out) {
  return /no\s+configuration|couldn'?t\s+find\s+a?\s*config|configuration\s+file|unable\s+to\s+(?:find|locate)\s+config/i.test(out ?? '');
}

// judgeLint: PURE per-language lint decision (no I/O) so the honesty/fail-safe
// branches are directly unit-testable without any linter installed. Inputs:
//   lang      — adapter language tag (for the detail string);
//   bin       — the linter binary, or null when the adapter has no lint command;
//   installed — did `<bin> --version` exit 0 (boolean);
//   r         — the lint command's run result {ok,code,out}, or null if not run.
// Order: no bin / not installed -> N/A; exit 0 -> PASS; could-not-run
// (unconfigured) -> N/A; otherwise (real violations) -> FAIL. A missing linter is
// NEVER a FAIL and an unconfigured one is NEVER a faked PASS.
export function judgeLint(lang, bin, installed, r) {
  if (!bin) return { lang, status: NA, detail: `${lang}: adapter has no lint command` };
  if (!installed) return { lang, status: NA, detail: `${lang}: ${bin} not installed` };
  if (r && r.ok) return { lang, status: PASS, detail: `${lang}: ${bin} clean` };
  if (r && unconfigured(r.out)) return { lang, status: NA, detail: `${lang}: ${bin} installed but unconfigured (no project config) — not run` };
  return { lang, status: FAIL, detail: `${lang}: ${bin} exit ${r ? r.code : 'n/a'}` };
}

// probeLintLang: I/O wrapper around judgeLint for one language. Loads the
// adapter, probes whether the linter is installed, and (only then) shells the
// lint command — deferring the verdict to the pure judgeLint.
function probeLintLang(lang, root, exec) {
  const { lint } = loadAdapter(lang);
  const bin = lintBinary(lint);
  if (!bin) return judgeLint(lang, null, false, null);
  const installed = linterInstalled(bin, root, exec);
  const [cmd, args] = splitCmd(lint);
  const r = installed ? exec(cmd, args, {}, root) : null;
  return judgeLint(lang, bin, installed, r);
}

// probeLint: aggregate per-language lint into the single `lint` criterion.
// A PASS requires every detected language to produce a real clean verdict:
// one missing/unconfigured tool keeps the aggregate N/A so a green ecosystem
// cannot mask a production-blocking tool gap in another.
export function probeLint(root = ROOT, exec = run) {
  const langs = projectLanguages(root);
  if (langs.length === 0) return result('lint', NA, 'no source languages owned by this project detected');
  // Manifest-aware languages are planned below so each command receives the
  // project root as cwd instead of an arbitrary repository root.
  const per = langs
    .filter((lang) => !PROJECT_LINT_LANGS.includes(lang))
    .map((lang) => probeLintLang(lang, root, exec));
  per.push(...probeProjectOperations(root, 'lint', exec));
  const detail = per.map((p) => p.detail).join('; ');
  if (per.some((p) => p.status === FAIL)) return result('lint', FAIL, detail);
  if (per.some((p) => p.status === NA)) return result('lint', NA, detail);
  return result('lint', PASS, detail);
}

// coverage >= threshold  <-  per-language coverage tools from the adapters (go
// test -coverprofile / pytest --cov / vitest --coverage). Like probeLint, this
// upgrades coverage from a STATIC N/A into an executable, framework-backed
// criterion. HONESTY/FAIL-SAFE identical to lint: a missing OR can't-run tool
// (no module/tests/config) is N/A, never FAIL; only a real run below threshold
// FAILs. The pure decision is adapters.judgeCoverage (unit-testable with no tool
// installed). N/A if ANY detected language is N/A, so one configured ecosystem
// cannot mask a missing coverage command/tool in another; only all-real results
// aggregate to PASS or FAIL.

// Directories that are copier-owned or generated: a scaffold's harness/ is
// TOOLING, not the product, so its own suite must not define project coverage.
const PROJECT_SCOPE_SKIP = new Set([
  'harness', 'skills', 'scripts', 'docs', 'examples', '.git', '.forge', '.agent',
  '.github', 'node_modules', 'dist', 'build', 'coverage', 'target', 'vendor',
  '__pycache__',
]);
const PROJECT_SCOPE_MAX_FILES = 200;
const PROJECT_SCOPE_MAX_ENTRIES = 4000;
const SCOPE_TEST_FILE = /^(?:test_.*|.*_test)\.py$/;

// Language -> source extensions for the "does the project itself own any code
// in this language?" question (the adapter detector also counts .mjs as
// typescript, which is why a scaffold looks like a TypeScript project).
const COVERAGE_SOURCE_EXT = {
  python: ['.py'], go: ['.go'], rust: ['.rs'], java: ['.java'],
  typescript: ['.ts', '.tsx', '.js', '.jsx', '.mjs', '.cjs', '.mts', '.cts'],
};

function projectFlavor(root) {
  try {
    const match = /^repository_flavor:\s*(\S+)/m.exec(
      readFileSync(join(root, '.agent', 'project.yml'), 'utf8'));
    return match ? match[1] : '';
  } catch {
    return '';
  }
}

// projectOwnedPaths: what a GENERATED project owns outside the copied tooling.
//   null  -> not a scaffold (ForgeOS source repo, plain directory, fixtures):
//            keep the historical whole-repository behavior;
//   { tests, extensions } -> the scaffold's own Python test files and source
//            extensions (harness/, skills/, scripts/, examples/ are tooling).
export function projectOwnedPaths(root) {
  if (projectFlavor(root) !== 'scaffolded_project') return null;
  const tests = [];
  const extensions = new Set();
  let visited = 0;
  const walk = (dir) => {
    let entries;
    try {
      entries = readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      if (++visited > PROJECT_SCOPE_MAX_ENTRIES
          || tests.length >= PROJECT_SCOPE_MAX_FILES) return;
      const full = join(dir, entry.name);
      if (entry.isDirectory()) {
        if (!PROJECT_SCOPE_SKIP.has(entry.name)) walk(full);
      } else if (entry.isFile()) {
        const ext = extname(entry.name);
        extensions.add(ext);
        if (SCOPE_TEST_FILE.test(entry.name)) {
          tests.push(relative(root, full).split('\\').join('/'));
        }
      }
    }
  };
  walk(root);
  return { tests: tests.sort(), extensions };
}

// projectLanguages: the detected languages this project actually owns. In a
// generated project the copied harness/ tree is tooling, so its .mjs/.py files
// must not make lint/coverage look applicable to the product.
function projectLanguages(root) {
  const detected = detectLanguages(root);
  const owned = projectOwnedPaths(root);
  if (!owned) return detected;
  return detected.filter((lang) => COVERAGE_SOURCE_EXT[lang]
    ?.some((ext) => owned.extensions.has(ext)));
}

// withGoCoverageTotal: append `go tool cover -func` totals so the machine
// percentage comes from the tool, not from a hand-parsed table.
function withGoCoverageTotal(lang, runResult, artifactRels, paths, root, exec) {
  if (lang !== 'go' || !runResult?.ok || paths.length !== 1) return runResult;
  let info;
  try {
    assertCoveragePathParents(root, paths[0], 'coverage artifact path');
    info = lstatSync(paths[0]);
  } catch (error) {
    if (error?.code === 'ENOENT') return runResult;
    throw error;
  }
  if (!info.isFile() || info.isSymbolicLink()) return runResult;
  const total = exec('go', ['tool', 'cover', `-func=${artifactRels[0]}`], {}, root);
  if (!total.ok) return runResult;
  return { ...runResult, out: [runResult.out, total.out].filter(Boolean).join('\n') };
}

function withMachineCoverage(lang, runResult, report, root) {
  if (lang !== 'python' && lang !== 'typescript') return runResult;
  try {
    return { ...runResult, coveragePercent: readCoverageReportPercent(lang, root, report) };
  } catch (error) {
    return { ...runResult, coverageError: error.message };
  }
}

// probeCoverageLang: I/O wrapper around judgeCoverage for one language. It loads
// the adapter's coverage command, probes whether that tool is installed, and only
// then shells it — deferring the verdict to the pure judgeCoverage.
function probeCoverageLang(lang, threshold, root, exec) {
  const { coverage } = loadAdapter(lang);
  const reportRel = loadAdapterDocument(lang)?.commands?.coverage?.report;
  const bin = coverageBinary(coverage);
  if (!bin) return judgeCoverage(lang, null, false, null, threshold);
  const owned = projectOwnedPaths(root);
  if (owned && !COVERAGE_SOURCE_EXT[lang]?.some((ext) => owned.extensions.has(ext))) {
    return {
      status: NA,
      detail: `${lang}: no project-owned sources outside copied tooling — nothing to measure`,
    };
  }
  const scope = owned && lang === 'python' ? owned.tests : null;
  if (scope && scope.length === 0) {
    return { status: NA, detail: 'python: no project-owned tests outside harness/' };
  }
  // Tool-aware install probe: `go version`, else `<bin> --version` (see
  // versionProbeArgs — `go --version` would falsely read as "not installed").
  const environment = lang === 'python'
    ? {
      PYTHONDONTWRITEBYTECODE: '1',
      ...(scope ? { FORGE_COVERAGE_SCOPE: JSON.stringify(scope) } : {}),
    }
    : {};
  const installed = exec(bin, versionProbeArgs(bin), environment, root).ok;
  if (!installed) return judgeCoverage(lang, bin, false, null, threshold);
  const artifactRels = coverageArtifacts(coverage);
  const machineReport = lang === 'python' || lang === 'typescript';
  const missingReport = machineReport && typeof reportRel !== 'string';
  const layout = resolveCoverageLayout(
    root, artifactRels, machineReport && !missingReport ? reportRel : null);
  const [cmd, args] = splitCmd(coverage);
  const r = runPreservingCoverageArtifacts(layout.artifacts, root, () => {
    const covered = exec(cmd, args, environment, root);
    if (missingReport) return { ...covered, coverageError: 'adapter has no report path' };
    const withTotal = withGoCoverageTotal(
      lang, covered, artifactRels, layout.artifacts, root, exec);
    return withMachineCoverage(lang, withTotal, layout.report, root);
  });
  return judgeCoverage(lang, bin, true, r, threshold);
}

// probeCoverage: aggregate per-language coverage into the single `coverage`
// criterion (mirrors probeLint). N/A when no source languages are detected OR
// every detected language is N/A (no installed/runnable coverage tool). FAIL if
// any language is below threshold. Otherwise PASS.
export function probeCoverage(root = ROOT, exec = run) {
  const langs = projectLanguages(root);
  if (langs.length === 0) return result('coverage', NA, 'no source languages owned by this project detected');
  // The line-coverage floor is the project's mode×lifecycle threshold (central knob:
  // .agent/project.yml × modes.yml — see resolveCoverageThreshold for the resolution,
  // its missing-file FAIL-SAFE, and why an N/A here is unaffected), NOT a hardcoded 60.
  const threshold = resolveCoverageThreshold(root);
  const per = langs.map((lang) => probeCoverageLang(lang, threshold, root, exec));
  const detail = per.map((p) => p.detail).join('; ');
  if (per.some((p) => p.status === FAIL)) return result('coverage', FAIL, detail);
  if (per.some((p) => p.status === NA)) return result('coverage', NA, detail);
  return result('coverage', PASS, detail);
}
