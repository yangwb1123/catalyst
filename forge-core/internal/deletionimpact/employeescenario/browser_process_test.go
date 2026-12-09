package employeescenario

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"forgeos/forge-core/internal/execbound"
)

//go:embed testdata/employee_browser.py
var employeeBrowserRunner string

const employeeBrowserObservationAPI = "forgeos.test.synthetic-employee-browser-observation/v1"

var employeeBrowserVersion = regexp.MustCompile(`^[0-9]{1,5}(\.[0-9]{1,5}){1,3}$`)

type employeeBrowserTools struct {
	python, chrome string
}

type employeeBrowserInput struct {
	BaseURL    string `json:"base_url"`
	Branch     string `json:"branch"`
	ChromePath string `json:"chrome_path"`
	Token      string `json:"token"`
}

type employeeBrowserObservation struct {
	APIVersion              string `json:"api_version"`
	Branch                  string `json:"branch"`
	BrowserVersion          string `json:"browser_version"`
	CancelDeleteRequests    int    `json:"cancel_delete_requests"`
	ConfirmedDeleteRequests int    `json:"confirmed_delete_requests"`
	DeleteStatus            int    `json:"delete_status"`
	GetRequests             int    `json:"get_requests"`
	HTMLSHA256              string `json:"html_sha256"`
	ScriptSHA256            string `json:"script_sha256"`
	VisibleEmployeeIDs      []int  `json:"visible_employee_ids"`
}

func requireEmployeeBrowserExecutable(t *testing.T, variable string) string {
	t.Helper()
	selected := os.Getenv(variable)
	if !filepath.IsAbs(selected) || filepath.Clean(selected) != selected {
		t.Fatalf("employee browser opt-in requires an absolute normalized executable in %s", variable)
	}
	resolved, err := filepath.EvalSymlinks(selected)
	if err != nil {
		t.Fatalf("employee browser executable in %s cannot be resolved", variable)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("employee browser executable in %s is not an executable regular file", variable)
	}
	return resolved
}

func runEmployeeBrowser(t *testing.T, ctx context.Context, python string, input employeeBrowserInput) employeeBrowserObservation {
	t.Helper()
	stdin, err := json.Marshal(input)
	if err != nil || len(stdin) > 8192 {
		t.Fatal("employee browser input encoding exceeded its contract")
	}
	defer clear(stdin)
	root := t.TempDir()
	result := execbound.RunObserved(ctx, []string{python, "-B", "-c", employeeBrowserRunner},
		execbound.Options{Timeout: 35 * time.Second, MaxOutputBytes: 8192}, execbound.CaptureSplit,
		execbound.Spec{Dir: root, Env: employeeBrowserEnvironment(root), Stdin: stdin, ExecutablePath: python},
		execbound.ObservationOptions{})
	execution := result.Execution
	if execution.Termination != execbound.TerminationExited || !execution.DrainComplete ||
		execution.ExitCode == nil || *execution.ExitCode != 0 || !completeEmployeeBrowserStream(result.Stdout) ||
		!completeEmployeeBrowserStream(result.Stderr) {
		// Child errors may quote input. Report only enums, never argv, stdout,
		// stderr, requests, tokens, or any other subprocess content.
		t.Fatalf("employee browser subprocess failed or was incomplete (branch=%s termination=%s)", input.Branch, execution.Termination)
	}
	return parseEmployeeBrowserObservation(t, result.Stdout.Retained)
}

func employeeBrowserEnvironment(root string) []string {
	environment := []string{
		"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "TMPDIR=" + root,
		"XDG_CONFIG_HOME=" + filepath.Join(root, "config"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"),
	}
	// Preserve the installed interpreter's user-site package location, not its
	// general environment. Do not redirect or expose the account home.
	if home, ok := os.LookupEnv("HOME"); ok {
		environment = append(environment, "HOME="+home)
	}
	return environment
}

func completeEmployeeBrowserStream(stream execbound.StreamObservation) bool {
	return !stream.CountOverflow && stream.Bytes == uint64(len(stream.Retained))
}

func parseEmployeeBrowserObservation(t *testing.T, raw []byte) employeeBrowserObservation {
	t.Helper()
	var value employeeBrowserObservation
	if json.Unmarshal(raw, &value) != nil || value.APIVersion != employeeBrowserObservationAPI ||
		!employeeBrowserVersion.MatchString(value.BrowserVersion) {
		t.Fatal("employee browser subprocess produced an invalid observation")
	}
	exact, err := json.Marshal(value)
	if err != nil || !bytes.Equal(exact, bytes.TrimSuffix(raw, []byte{'\n'})) {
		t.Fatal("employee browser subprocess observation is not exact closed JSON")
	}
	return value
}

func employeeBrowserDigest(source []byte) string {
	digest := sha256.Sum256(source)
	return hex.EncodeToString(digest[:])
}
