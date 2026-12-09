package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type apiEventCLIGolden struct {
	Capture    string                    `json:"project_source_production_base64url"`
	Selections []apiEventCLIGoldenChoice `json:"selections"`
}

type apiEventCLIGoldenChoice struct {
	Expected string `json:"expected_projection_base64url"`
	Path     string `json:"path"`
	Profile  string `json:"profile"`
	Source   string `json:"raw_source_base64url"`
}

func TestRunReplaysFrozenProjectionBytes(t *testing.T) {
	fixture := readAPICLIGolden(t)
	capture := decodeAPICLIGolden(t, fixture.Capture)
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	for _, selection := range fixture.Selections {
		t.Run(selection.Profile, func(t *testing.T) {
			source := decodeAPICLIGolden(t, selection.Source)
			want := append(decodeAPICLIGolden(t, selection.Expected), '\n')
			for _, framing := range []struct{ name, suffix string }{{"bare", ""}, {"terminal_lf", "\n"}} {
				t.Run(framing.name, func(t *testing.T) {
					args := apiCLIArgs(t, selection, append(bytes.Clone(capture), framing.suffix...), source)
					var stdout, stderr bytes.Buffer
					if status := run(args, &stdout, &stderr); status != 0 || stderr.Len() != 0 {
						t.Fatalf("exit=%d stderr=%q", status, stderr.String())
					}
					if !bytes.Equal(stdout.Bytes(), want) {
						t.Fatalf("stdout not exact frozen projection plus LF: got %d bytes, want %d", stdout.Len(), len(want))
					}
				})
			}
		})
	}
}

func TestRunRejectsInvalidProjectionInputsWithoutOutput(t *testing.T) {
	fixture := readAPICLIGolden(t)
	capture := decodeAPICLIGolden(t, fixture.Capture)
	event, http := fixture.Selections[0], fixture.Selections[1]
	source := decodeAPICLIGolden(t, event.Source)
	wrongSource := bytes.Replace(source, []byte("Forge Prompt accepted"), []byte("Forge prompt accepted"), 1)
	if bytes.Equal(wrongSource, source) || len(wrongSource) != len(source) || !json.Valid(wrongSource) {
		t.Fatal("source mutation must retain JSON syntax and byte count")
	}
	wrongProfile, wrongPath, unknownProfile := event, event, event
	wrongProfile.Profile, wrongPath.Path = http.Profile, http.Path
	unknownProfile.Profile = "unknown-profile"
	for _, test := range []struct {
		name            string
		selection       apiEventCLIGoldenChoice
		capture, source []byte
	}{
		{"same-size-source-drift", event, capture, wrongSource},
		{"unknown-profile", unknownProfile, capture, source},
		{"other-supported-profile", wrongProfile, capture, source},
		{"other-captured-logical-path", wrongPath, capture, source},
		{"capture-crlf", event, append(bytes.Clone(capture), '\r', '\n'), source},
		{"capture-double-lf", event, append(bytes.Clone(capture), '\n', '\n'), source},
		{"capture-trailing-space", event, append(bytes.Clone(capture), ' '), source},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertAPICLIFailure(t, apiCLIArgs(t, test.selection, test.capture, test.source), 1)
		})
	}
}

func TestRunRejectsInvalidArgumentsWithoutOutput(t *testing.T) {
	fixture := readAPICLIGolden(t)
	selection := fixture.Selections[0]
	valid := apiCLIArgs(t, selection, decodeAPICLIGolden(t, fixture.Capture), decodeAPICLIGolden(t, selection.Source))
	for _, test := range []struct {
		name string
		args []string
	}{
		{"no-arguments", nil},
		{"unknown-option", append(slices.Clone(valid), "--unknown", "value")},
		{"duplicate-option", append(slices.Clone(valid), "--profile", selection.Profile)},
		{"positional-argument", append(slices.Clone(valid), "positional")},
		{"missing-value", valid[:len(valid)-1]},
	} {
		t.Run(test.name, func(t *testing.T) { assertAPICLIFailure(t, test.args, 2) })
	}
	for i := 0; i < len(valid); i += 2 {
		t.Run("missing-"+valid[i][2:], func(t *testing.T) {
			assertAPICLIFailure(t, slices.Delete(slices.Clone(valid), i, i+2), 2)
		})
	}
}

func TestRunReportsProjectionWriteFailure(t *testing.T) {
	fixture := readAPICLIGolden(t)
	selection := fixture.Selections[0]
	args := apiCLIArgs(t, selection, decodeAPICLIGolden(t, fixture.Capture), decodeAPICLIGolden(t, selection.Source))
	var stdout apiCLIErrorWriter
	var stderr bytes.Buffer
	if status := run(args, &stdout, &stderr); status != 1 || !stdout.attempted || stderr.Len() == 0 {
		t.Fatalf("exit=%d output attempted=%t stderr=%q", status, stdout.attempted, stderr.String())
	}
}

type apiCLIErrorWriter struct{ attempted bool }

func (writer *apiCLIErrorWriter) Write([]byte) (int, error) {
	writer.attempted = true
	return 0, errors.New("discarded projection output")
}

func assertAPICLIFailure(t *testing.T, args []string, want int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if status := run(args, &stdout, &stderr); status != want || stdout.Len() != 0 || stderr.Len() == 0 {
		t.Fatalf("exit=%d want=%d stdout=%d bytes stderr=%q", status, want, stdout.Len(), stderr.String())
	}
}

func readAPICLIGolden(t *testing.T) apiEventCLIGolden {
	t.Helper()
	path := filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", "source-bound-api-event-declarations-v1.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture apiEventCLIGolden
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Selections) != 2 || fixture.Selections[0].Profile == fixture.Selections[1].Profile {
		t.Fatal("frozen CLI input must contain both distinct projections")
	}
	return fixture
}

func decodeAPICLIGolden(t *testing.T, encoded string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) == 0 || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		t.Fatal("invalid frozen Base64URL input")
	}
	return raw
}

func apiCLIArgs(t *testing.T, selection apiEventCLIGoldenChoice, capture, source []byte) []string {
	t.Helper()
	dir := t.TempDir()
	captureFile, sourceFile := filepath.Join(dir, "capture.input"), filepath.Join(dir, "source.input")
	if err := os.WriteFile(captureFile, capture, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourceFile, source, 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"--profile", selection.Profile, "--path", selection.Path,
		"--capture-file", captureFile, "--source-file", sourceFile}
}
