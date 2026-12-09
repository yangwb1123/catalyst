//go:build unix

package golexicalhttpcmd

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/graphsnapshot"
)

func TestGraphTraceCLIEmitsExactBaseAndNamedLinkedTargets(t *testing.T) {
	root := captureTaskdCorpus(t)
	common := []string{"--repo", root, "--module", ".", "--run", "cli-fixture", "--project", "taskd-example"}
	var graph golexicalhttp.CompositeView
	runGraphCommand(t, append([]string{"graph"}, common...), &graph)
	checkGraphTraceBase(t, graph.BaseEnvelopeBase64URL, graph.BaseEnvelopeSHA256)
	if graph.FreshnessStatus != "unknown" || len(graph.Routes) != 5 {
		t.Fatal("graph command did not preserve scope and literal operation count")
	}

	traceArgs := append(append([]string{"graph-trace"}, common...),
		"--constructor-package", "example/taskd/internal/httpapi", "--constructor-name", "New",
		"--method", "PATCH", "--pattern", "/tasks/")
	var trace golexicalhttp.CompositeTrace
	runGraphCommand(t, traceArgs, &trace)
	checkGraphTraceBase(t, trace.BaseEnvelopeBase64URL, trace.BaseEnvelopeSHA256)
	if trace.Status != "lexical_paths_observed" || len(trace.Paths) != 6 || len(trace.TestReferences) != 2 {
		t.Fatal("composed trace lacks linked evidence paths")
	}
	if !slices.ContainsFunc(trace.Nodes, func(node golexicalhttp.OverlayNode) bool {
		return node.IdentityProfile == "go-interface-method-declaration-lexical-v1" &&
			node.Components[len(node.Components)-1] == "Complete"
	}) {
		t.Fatal("graph-trace alone could not identify its declaration target")
	}
	if status := gitFixture(t, root, "status", "--porcelain"); len(status) != 0 {
		t.Fatal("explicit capture modified the sample worktree")
	}
}

func runGraphCommand(t *testing.T, args []string, result any) {
	t.Helper()
	var output, diagnostic bytes.Buffer
	code := Command(context.Background(), args, &output, &diagnostic)
	if code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("explicit node graph command failed (%d): %s", code, &diagnostic)
	}
	if err := json.Unmarshal(output.Bytes(), result); err != nil {
		t.Fatal(err)
	}
}

func checkGraphTraceBase(t *testing.T, encoded, digest string) {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	base, err := graphsnapshot.DecodeTestSource(raw)
	if err != nil || !bytes.Equal(base.JSON(), raw) || base.SHA256() != digest {
		t.Fatalf("CLI base bytes are not the exact ADR-0066 wire: %v", err)
	}
}

func captureTaskdCorpus(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := os.DirFS(filepath.Join("..", "..", "..", "examples", "go-taskd"))
	err = fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !entry.Type().IsRegular() {
			return err
		}
		if name != "go.mod" && !strings.HasSuffix(name, ".go") {
			return nil
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		raw, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	gitFixture(t, root, "init", "-q")
	gitFixture(t, root, "add", "--", ".")
	gitFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
	return root
}

func gitFixture(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git failed: %v: %s", err, output)
	}
	return output
}
