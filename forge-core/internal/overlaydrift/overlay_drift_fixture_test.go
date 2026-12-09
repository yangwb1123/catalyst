//go:build unix

package overlaydrift

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/releaseworkflowlexical"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	fixtureOverlayPath = "source-aligned-observation-overlay-v1.json"
	fixtureOverlaySHA  = "34890039303bfbf388815970e2840328f620d5278c1def2a56eec98aa5fc2319"
	fixtureBasePath    = "source-bound-http-contract-impact-prescan-v1.json"
	fixtureBaseSHA     = "7137bf31d41c46bdb3aa29873d412747ae997faf481a635ef37efe5b3c2f859a"
	fixtureEventsPath  = "source-bound-event-topology-prescan-v1.json"
	fixtureEventsSHA   = "95eeff8892a3aea23bab2074657ab59ca94326d99f0028d439e0a1a084fbc138"
)

type driftFixture struct {
	request         Request
	baselineOverlay []byte
}

func loadDriftFixture(t *testing.T) driftFixture {
	t.Helper()
	var wrapper struct {
		BaseHTTPFixtureSHA256      string `json:"base_http_fixture_sha256"`
		EventTopologyFixtureSHA256 string `json:"event_topology_fixture_sha256"`
		Expected                   string `json:"expected_overlay_base64url"`
		Production                 string `json:"project_source_production_base64url"`
		Release                    string `json:"release_workflow_base64url"`
	}
	readPinnedDriftFixture(t, fixtureOverlayPath, fixtureOverlaySHA, &wrapper)
	if wrapper.BaseHTTPFixtureSHA256 != fixtureBaseSHA || wrapper.EventTopologyFixtureSHA256 != fixtureEventsSHA {
		t.Fatal("frozen overlay prerequisites changed")
	}
	base := loadDriftBaseline(t)
	base.ProjectProduction = driftFixtureBase64(t, wrapper.Production)
	inputs := sourcealignedindex.OverlayInputs{
		ReleaseWorkflow: driftFixtureBase64(t, wrapper.Release), Event: loadDriftEventInput(t),
	}
	return driftFixture{
		request:         Request{Baseline: base, Overlay: inputs},
		baselineOverlay: driftFixtureBase64(t, wrapper.Expected),
	}
}

func loadDriftBaseline(t *testing.T) sourcealignedindex.ExtendedRequest {
	t.Helper()
	var wrapper struct {
		Common struct {
			GoProduction string `json:"go_dependency_production_base64url"`
			GoFiles      []struct {
				Path    string `json:"path"`
				Content string `json:"content_base64url"`
			} `json:"go_selected_files"`
			SQLitePath     string `json:"sqlite_path"`
			SQLiteConstant string `json:"sqlite_const_identifier"`
			SQLiteSource   string `json:"sqlite_source_base64url"`
			EventPath      string `json:"event_path"`
			EventSource    string `json:"event_source_base64url"`
			HTTPPath       string `json:"http_path"`
		} `json:"common"`
		Index struct {
			HTTPSource string `json:"http_source_base64url"`
		} `json:"index"`
	}
	readPinnedDriftFixture(t, fixtureBasePath, fixtureBaseSHA, &wrapper)
	common := wrapper.Common
	files := make([]golexicalhttp.SourceFile, len(common.GoFiles))
	for i, file := range common.GoFiles {
		files[i] = golexicalhttp.SourceFile{Path: file.Path, Content: driftFixtureBase64(t, file.Content)}
	}
	return sourcealignedindex.ExtendedRequest{
		GoProduction: driftFixtureBase64(t, common.GoProduction), GoFiles: files,
		SQLitePath: common.SQLitePath, SQLiteConstant: common.SQLiteConstant,
		SQLiteSource: driftFixtureBase64(t, common.SQLiteSource),
		Event:        sourcealignedindex.ContractSource{Path: common.EventPath, Source: driftFixtureBase64(t, common.EventSource)},
		HTTP:         sourcealignedindex.ContractSource{Path: common.HTTPPath, Source: driftFixtureBase64(t, wrapper.Index.HTTPSource)},
	}
}

func loadDriftEventInput(t *testing.T) *sourcealignedindex.EventOverlayInput {
	t.Helper()
	var wrapper struct {
		Documents []struct {
			Path   string `json:"path"`
			Source string `json:"source_base64url"`
		} `json:"documents"`
		RegistryPath  string                 `json:"registry_path"`
		Registry      string                 `json:"registry_source_base64url"`
		Sender        eventtopology.Endpoint `json:"sender"`
		ExpectedRoles []string               `json:"expected_consumer_roles"`
	}
	readPinnedDriftFixture(t, fixtureEventsPath, fixtureEventsSHA, &wrapper)
	event := &sourcealignedindex.EventOverlayInput{
		RegistryPath: wrapper.RegistryPath, RegistrySource: driftFixtureBase64(t, wrapper.Registry),
		Sender: wrapper.Sender, ExpectedConsumerRoles: wrapper.ExpectedRoles,
	}
	for _, document := range wrapper.Documents {
		event.Documents = append(event.Documents, eventtopology.DocumentSource{
			Path: document.Path, Source: driftFixtureBase64(t, document.Source),
		})
	}
	return event
}

func readPinnedDriftFixture(t *testing.T, path, sha string, target any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", path))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 || len(raw) > 2<<20 || driftFixtureDigest(raw) != sha {
		t.Fatalf("fixture is not its exact bounded upstream recording: %s", path)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

func driftFixtureBase64(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) == 0 || base64.RawURLEncoding.EncodeToString(raw) != value {
		t.Fatal("frozen source lacks exact nonempty base64url bytes")
	}
	return raw
}

func driftFixtureDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type driftComparison struct{ root, git string }

func newDriftComparison(t *testing.T, request Request) driftComparison {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	result := driftComparison{root, git}
	for _, file := range request.Baseline.GoFiles {
		result.write(t, file.Path, file.Content)
	}
	result.write(t, request.Baseline.SQLitePath, request.Baseline.SQLiteSource)
	result.write(t, request.Baseline.Event.Path, request.Baseline.Event.Source)
	result.write(t, request.Baseline.HTTP.Path, request.Baseline.HTTP.Source)
	result.write(t, releaseworkflowlexical.WorkflowPath, request.Overlay.ReleaseWorkflow)
	event := request.Overlay.Event
	result.write(t, event.RegistryPath, event.RegistrySource)
	for _, document := range event.Documents {
		result.write(t, document.Path, document.Source)
	}
	result.runGit(t, "init", "-q", "--object-format=sha1", "--template=")
	result.runGit(t, "add", "--", ".")
	result.runGit(t, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath="+os.DevNull, "commit", "-qm", "comparison capture sources")
	return result
}

func (c driftComparison) write(t *testing.T, path string, raw []byte) {
	t.Helper()
	location := filepath.Join(c.root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(location), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(location, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (c driftComparison) runGit(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, c.git, append([]string{"-C", c.root, "-c", "core.autocrlf=false"}, args...)...)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z"}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("disposable comparison Git %q: %v: %s", args, err, output)
	}
}

func (c driftComparison) capture(t *testing.T, projectID, runID string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	capture, err := projectsnapshot.Capture(ctx, c.root, []string{"PATH=" + filepath.Dir(c.git)}, projectID, runID)
	if err != nil {
		t.Fatal(err)
	}
	return capture.JSON()
}

func decodeFixtureCapture(t *testing.T, raw []byte) projectsnapshot.Envelope {
	t.Helper()
	parsed, err := projectsnapshot.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Envelope()
}

func driftFixtureCanonical(t *testing.T, value any) []byte {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'})
}
