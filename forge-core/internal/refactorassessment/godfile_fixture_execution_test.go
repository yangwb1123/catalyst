package refactorassessment

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/execbound"
)

const godFileFixtureModule = "example.test/godfile"

var godFileFixtureTests = [...]string{
	"TestLegacyCharacterization", "TestPricingSeamPreservesFacade", "TestPricingSeamRollback",
}

type godFileFixtureInput struct {
	name string
	data []byte
}

// TestGodFileFixtureCharacterizationAndRollback exercises fixture behavior only.
// It neither executes a production migration nor asserts approval to perform one.
func TestGodFileFixtureCharacterizationAndRollback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("synthetic replay uses the Linux bounded-process and private Go config setup")
	}
	root := t.TempDir()
	scratch := t.TempDir()
	source, methods := godFileFixtureSource()
	if bytes.Count(source, []byte("\n")) != 1200 || len(methods) != 35 || len(godFileFixtureDependencies(methods)) != 18 {
		t.Fatal("synthetic OrderService no longer matches the case study size")
	}
	inputs := []godFileFixtureInput{
		{"go.mod", []byte("module " + godFileFixtureModule + "\n\ngo 1.26.1\n")},
		{"order_service.go", source},
		{"pricing_seam.go", []byte(godFileFixturePricingSeam)},
		{"characterization_test.go", []byte(godFileFixtureChildTests(methods))},
	}
	for _, input := range inputs {
		writeGodFileFixtureInput(t, filepath.Join(root, input.name), input.data)
	}
	tool := godFileFixtureGo(t)
	spec := execbound.Spec{Dir: root, Env: godFileFixtureEnvironment(t, tool, scratch), ExecutablePath: tool}
	telemetry := runGodFileFixtureGo(t, spec, "env", "GOTELEMETRY")
	if string(telemetry) != "off\n" {
		t.Fatalf("private Go telemetry mode is %q, want off", telemetry)
	}
	filter := "^(" + strings.Join(godFileFixtureTests[:], "|") + ")$"
	trace := runGodFileFixtureGo(t, spec, "test", "-json", "-count=1", "-mod=readonly", "-buildvcs=false", "-p=2", "-run", filter, ".")
	verifyGodFileFixtureTrace(t, trace)
	for _, input := range inputs {
		got, err := os.ReadFile(filepath.Join(root, input.name))
		if err != nil || !bytes.Equal(got, input.data) {
			t.Fatalf("replay changed fixture input %s: %v", input.name, err)
		}
	}
	t.Logf("synthetic replay passed %s; OrderService SHA-256 %x", strings.Join(godFileFixtureTests[:], ", "), sha256.Sum256(source))
}

func godFileFixtureGo(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(filepath.Join(runtime.GOROOT(), "bin", "go"))
	if err != nil || !filepath.IsAbs(path) {
		t.Fatalf("cannot resolve installed Go executable: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed Go executable is not a regular executable: %v", err)
	}
	return path
}

func godFileFixtureEnvironment(t *testing.T, goPath, scratch string) []string {
	t.Helper()
	config := filepath.Join(scratch, "config")
	telemetry := filepath.Join(config, "go", "telemetry")
	if err := os.MkdirAll(telemetry, 0o700); err != nil {
		t.Fatal(err)
	}
	writeGodFileFixtureInput(t, filepath.Join(telemetry, "mode"), []byte("off\n"))
	return []string{
		"PATH=" + filepath.Dir(goPath) + ":/usr/bin:/bin", "TMPDIR=" + scratch, "XDG_CONFIG_HOME=" + config,
		"GOCACHE=" + filepath.Join(scratch, "cache"), "GOMODCACHE=" + filepath.Join(scratch, "mod"),
		"GOPATH=" + filepath.Join(scratch, "gopath"), "CGO_ENABLED=0", "GOMAXPROCS=2",
		"GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOVCS=*:off", "GOWORK=off",
	}
}

func writeGodFileFixtureInput(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func runGodFileFixtureGo(t *testing.T, spec execbound.Spec, args ...string) []byte {
	t.Helper()
	result := execbound.RunObserved(t.Context(), append([]string{"go"}, args...),
		execbound.Options{Timeout: 150 * time.Second, MaxOutputBytes: 1 << 20},
		execbound.CaptureSplit, spec, execbound.ObservationOptions{})
	execution := result.Execution
	if !execution.Started || !execution.DrainComplete || execution.Termination != execbound.TerminationExited ||
		execution.ExitCode == nil || *execution.ExitCode != 0 || result.Stderr.Bytes != 0 {
		t.Fatalf("fixture go %v did not exit cleanly: %s (%v)\nstdout: %s\nstderr: %s",
			args, execution.Termination, result.Legacy.Err, result.Stdout.Retained, result.Stderr.Retained)
	}
	for _, stream := range []execbound.StreamObservation{result.Stdout, result.Stderr, result.Combined} {
		if stream.CountOverflow || stream.Bytes != uint64(len(stream.Retained)) ||
			stream.SHA256 != stream.RetainedSHA256 || stream.SHA256 != sha256.Sum256(stream.Retained) {
			t.Fatal("fixture process output was not retained in full")
		}
	}
	return result.Stdout.Retained
}

type godFileFixtureEvent struct {
	Action  string
	Package string
	Test    string
}

func verifyGodFileFixtureTrace(t *testing.T, trace []byte) {
	t.Helper()
	stages := map[string]string{}
	for _, name := range godFileFixtureTests {
		stages[name] = ""
	}
	dec := json.NewDecoder(bytes.NewReader(trace))
	var started, passed bool
	for {
		var event godFileFixtureEvent
		if err := dec.Decode(&event); err != nil {
			if err != io.EOF {
				t.Fatalf("malformed fixture test trace: %v", err)
			}
			break
		}
		if event.Package != godFileFixtureModule || passed {
			t.Fatalf("unexpected fixture event %+v", event)
		}
		if event.Test != "" {
			if !started {
				t.Fatalf("test event before package start: %+v", event)
			}
			checkGodFileFixtureTestEvent(t, stages, event)
			continue
		}
		switch {
		case event.Action == "start" && !started:
			started = true
		case event.Action == "output" && started:
		case event.Action == "pass" && started:
			passed = true
		default:
			t.Fatalf("unexpected fixture package event %+v", event)
		}
	}
	if !passed {
		t.Fatal("missing fixture package pass event")
	}
	for name, stage := range stages {
		if stage != "pass" {
			t.Fatalf("fixture test %s did not run and pass exactly once: %q", name, stage)
		}
	}
}

func checkGodFileFixtureTestEvent(t *testing.T, stages map[string]string, event godFileFixtureEvent) {
	t.Helper()
	stage, exists := stages[event.Test]
	switch {
	case exists && event.Action == "run" && stage == "":
		stages[event.Test] = "run"
	case exists && event.Action == "output" && stage == "run":
	case exists && event.Action == "pass" && stage == "run":
		stages[event.Test] = "pass"
	default:
		t.Fatalf("unexpected fixture test event %+v after %q", event, stage)
	}
}
