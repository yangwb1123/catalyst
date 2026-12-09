package golexicalhttpcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"forgeos/forge-core/internal/gitworktreesource"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
)

func TestCommandPreservesExactAlreadyEncodedWire(t *testing.T) {
	raw := json.RawMessage(`{"path":"api/a&b<name>.go"}`)
	encoded, err := encodeCommandPayload(raw)
	if err != nil || !bytes.Equal(raw, encoded) {
		t.Fatal("canonical projection output was HTML-escaped or reframed")
	}
}

func TestInvalidArgumentsDoNotCaptureOrPublish(t *testing.T) {
	base := []string{"snapshot", "--repo", "/repo", "--module", ".", "--run", "r", "--project", "p"}
	sink := func(context.Context, string, string, string) (
		*gopackagedependencyobservationproducer.Production, []gitworktreesource.RegularFile, error,
	) {
		t.Fatal("invalid arguments triggered an ambient read")
		return nil, nil, nil
	}
	for _, args := range [][]string{
		nil, {"trace"}, {"snapshot", "--repo", "/repo"},
		append(append([]string{}, base...), "--project=p"),
		append(append([]string{}, base...), "--pattern=/tasks/"),
		{"trace", "--repo", "/repo", "--module", ".", "--run", "r", "--project", "p",
			"--constructor-package", "m/a", "--constructor-name", "New",
			"--method", "PATCH", "--pattern", "/tasks//"},
		{"trace", "--repo", "/repo", "--module", ".", "--run", "r", "--project", "p",
			"--constructor-package", "../httpapi", "--constructor-name", "New",
			"--method", "PATCH", "--pattern", "/tasks/"},
	} {
		var output, diagnostic bytes.Buffer
		code := command(context.Background(), args, &output, &diagnostic, sink)
		if code != 2 || output.Len() != 0 || !strings.Contains(diagnostic.String(), "usage:") {
			t.Fatalf("invalid arguments did not fail closed: %v (status=%d, %s)", args, code, &diagnostic)
		}
	}
}

func TestCaptureErrorProducesNoPartialGraph(t *testing.T) {
	called := 0
	capture := func(_ context.Context, root, module, run string) (
		*gopackagedependencyobservationproducer.Production, []gitworktreesource.RegularFile, error,
	) {
		called++
		if root != "/repo" || module != "app" || run != "capture-0" {
			t.Fatal("capture received inputs other than explicit selection")
		}
		return nil, nil, errors.New("source changed")
	}
	var output, diagnostic bytes.Buffer
	args := []string{"snapshot", "--repo", "/repo", "--module", "app",
		"--run", "capture-0", "--project", "example-project"}
	if code := command(context.Background(), args, &output, &diagnostic, capture); code != 1 ||
		called != 1 || output.Len() != 0 || !strings.Contains(diagnostic.String(), "source changed") {
		t.Fatalf("capture error did not fail without output: %d, %q, %q", code, &output, &diagnostic)
	}
}
