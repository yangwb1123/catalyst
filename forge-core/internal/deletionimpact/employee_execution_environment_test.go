package deletionimpact

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

type observedEmployeeGo struct {
	path   string
	bytes  int64
	sha256 string
}

func employeeObservedGo(t *testing.T) observedEmployeeGo {
	t.Helper()
	const maximum = 128 << 20
	path, err := filepath.EvalSymlinks(filepath.Join(runtime.GOROOT(), "bin", "go"))
	if err != nil || !filepath.IsAbs(path) {
		t.Fatal("installed Go executable is not available at its canonical path")
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal("cannot open installed Go executable for sealed observation")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Mode().Perm()&0o111 == 0 || stat.Size() <= 0 || stat.Size() > maximum {
		t.Fatal("installed Go executable is not an executable regular file within bounds")
	}
	checksum := sha256.New()
	count, err := io.Copy(checksum, io.LimitReader(file, maximum+1))
	verified, verifyErr := os.Stat(path)
	if err != nil || verifyErr != nil || !os.SameFile(stat, verified) ||
		stat.ModTime() != verified.ModTime() || count != stat.Size() || count != verified.Size() {
		t.Fatal("installed Go executable changed while reading")
	}
	return observedEmployeeGo{path: path, bytes: count, sha256: hex.EncodeToString(checksum.Sum(nil))}
}

func employeeObservedEnvironment(t *testing.T, goPath string) []string {
	t.Helper()
	userHome, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(userHome) {
		t.Fatal("local offline Go module cache requires a valid existing user home")
	}
	privateTemp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal("cannot resolve private fixture temporary directory")
	}
	config := configureEmployeeObservationTelemetry(t, privateTemp)
	// Preserve only the user's existing Go cache location. Network fetching,
	// ambient go/env, workspace overrides, and telemetry are disabled. This still does
	// not attest external dependency or compiler/OS identities.
	env := []string{"PATH=" + filepath.Dir(goPath) + ":/usr/bin:/bin", "GOPATH=" + filepath.Join(userHome, "go"),
		"GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOVCS=*:off", "GOWORK=off",
		"GOMODCACHE=" + filepath.Join(userHome, "go", "pkg", "mod"), "GOCACHE=" + filepath.Join(userHome, ".cache", "go-build"),
		"LANG=C.UTF-8", "TMPDIR=" + privateTemp, "XDG_CONFIG_HOME=" + config}
	slices.Sort(env)
	return env
}

func configureEmployeeObservationTelemetry(t *testing.T, privateTemp string) string {
	t.Helper()
	config := filepath.Join(privateTemp, "config")
	telemetry := filepath.Join(config, "go", "telemetry")
	if os.MkdirAll(telemetry, 0o700) != nil || os.WriteFile(filepath.Join(telemetry, "mode"), []byte("off\n"), 0o600) != nil {
		t.Fatal("cannot disable Go telemetry in private fixture configuration")
	}
	return config
}

func employeeObservationDigest(buf []byte) []byte {
	sum := sha256.Sum256(buf)
	return sum[:]
}
