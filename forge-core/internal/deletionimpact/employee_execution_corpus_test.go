package deletionimpact

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	employeeObservedMaxFiles = 128
	employeeObservedMaxFile  = 512 << 10
	employeeObservedMaxBytes = 4 << 20
	observedEmployeePackage  = "forge-core/internal/deletionimpact/employeescenario"
	observedEmployeeRuntime  = "forge-core/internal/deletionimpact/testdata/employee_runtime"
)

type employeeObservedFile struct {
	bytes  int64
	digest string
}

type employeeObservedCorpus struct {
	root  string
	files map[string]employeeObservedFile
}

// The observed subprocess compiles the checked-in employee scenario against
// a fresh copy of these local packages. External dependencies, the toolchain,
// and the operator checkout are not part of the temporary Git evidence.
func prepareEmployeeObservedCorpus(t *testing.T) employeeObservedCorpus {
	t.Helper()
	sourcePath, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := os.OpenRoot(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	defer checkout.Close()
	paths, err := employeeObservedPaths(checkout)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture := employeeGitFixture{root: root}
	corpus := employeeObservedCorpus{root: root, files: make(map[string]employeeObservedFile, len(paths))}
	var total int64
	for _, name := range paths {
		raw, err := readEmployeeObservedFile(checkout, name)
		if err != nil {
			t.Fatal(err)
		}
		if total += int64(len(raw)); total > employeeObservedMaxBytes {
			t.Fatal("employee execution source corpus exceeds its byte bound")
		}
		fixture.write(t, name, raw)
		corpus.files[name] = employeeObservedFile{bytes: int64(len(raw)), digest: rawDigest(raw)}
	}
	fixture.git(t, "init", "--quiet", "--template=", "--object-format=sha1")
	fixture.commit(t)
	return corpus
}

func employeeObservedPaths(checkout *os.Root) ([]string, error) {
	paths := []string{"forge-core/go.mod", "forge-core/go.sum",
		observedEmployeeRuntime + "/schema.rs", observedEmployeeRuntime + "/openapi.json",
		observedEmployeeRuntime + "/lifecycle-asset.json", observedEmployeeRuntime + "/route-association.json",
		observedEmployeeRuntime + "/fixture-marker.schema.json",
		observedEmployeePackage + "/testdata/employee.html", observedEmployeePackage + "/testdata/employee.js",
		observedEmployeePackage + "/testdata/employee_browser.py",
	}
	for _, directory := range []string{
		"forge-core/internal/authn", "forge-core/internal/controlstore", "forge-core/internal/platformcorecontract",
		"forge-core/internal/platformcorecontract/internal/wireprofile", "forge-core/internal/execbound",
		observedEmployeePackage, observedEmployeeRuntime,
	} {
		local, err := employeeObservedGoPaths(checkout, directory)
		if err != nil {
			return nil, err
		}
		paths = append(paths, local...)
		if len(paths) > employeeObservedMaxFiles {
			return nil, fmt.Errorf("employee execution source corpus exceeds its path bound")
		}
	}
	return paths, nil
}

func employeeObservedGoPaths(checkout *os.Root, name string) ([]string, error) {
	if err := checkEmployeeObservedParents(checkout, name); err != nil {
		return nil, err
	}
	info, err := checkout.Lstat(name)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("employee execution source %q is not a direct directory", name)
	}
	directory, err := checkout.Open(name)
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(employeeObservedMaxFiles + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(entries) > employeeObservedMaxFiles {
		return nil, fmt.Errorf("employee execution source directory %q exceeds its item bound", name)
	}
	var paths []string
	for _, entry := range entries {
		leaf := entry.Name()
		if !strings.HasSuffix(leaf, ".go") || (name != observedEmployeePackage && strings.HasSuffix(leaf, "_test.go")) {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("employee execution source %q is not regular", name+"/"+leaf)
		}
		paths = append(paths, name+"/"+leaf)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("employee execution source directory %q contains no eligible Go files", name)
	}
	return paths, nil
}

func readEmployeeObservedFile(checkout *os.Root, name string) ([]byte, error) {
	if err := checkEmployeeObservedParents(checkout, name); err != nil {
		return nil, err
	}
	before, err := checkout.Lstat(name)
	if err != nil || !before.Mode().IsRegular() || before.Size() > employeeObservedMaxFile {
		return nil, fmt.Errorf("employee execution source %q is not a bounded regular file", name)
	}
	file, err := checkout.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !sameEmployeeObservedFile(before, opened) {
		return nil, fmt.Errorf("employee execution source %q changed before reading", name)
	}
	raw, err := io.ReadAll(io.LimitReader(file, employeeObservedMaxFile+1))
	if err != nil {
		return nil, err
	}
	after, err := checkout.Lstat(name)
	if err != nil || int64(len(raw)) != before.Size() || !sameEmployeeObservedFile(before, after) {
		return nil, fmt.Errorf("employee execution source %q changed while reading", name)
	}
	if err := checkEmployeeObservedParents(checkout, name); err != nil {
		return nil, err
	}
	return raw, nil
}

func checkEmployeeObservedParents(checkout *os.Root, name string) error {
	if !filepath.IsLocal(name) || filepath.Clean(name) == "." {
		return fmt.Errorf("employee execution source %q is not a local path", name)
	}
	for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
		info, err := checkout.Lstat(parent)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("employee execution source %q has a non-directory or indirect parent", name)
		}
	}
	return nil
}

func sameEmployeeObservedFile(left, right os.FileInfo) bool {
	return os.SameFile(left, right) && left.Mode() == right.Mode() && left.Size() == right.Size() &&
		left.ModTime().Equal(right.ModTime())
}

func TestEmployeeObservedCorpusRejectsIndirectCheckoutPreimages(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("synthetic source symlink cases require Linux")
	}
	root := t.TempDir()
	fixture := employeeGitFixture{root: root}
	fixture.write(t, "actual/selected.go", []byte("package selected\n"))
	if err := os.Symlink("actual", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("selected.go", filepath.Join(root, "actual", "indirect.go")); err != nil {
		t.Fatal(err)
	}
	checkout, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer checkout.Close()
	for _, path := range []string{"alias/selected.go", "actual/indirect.go"} {
		if _, err := readEmployeeObservedFile(checkout, path); err == nil {
			t.Errorf("indirect preimage %q was copied", path)
		}
	}
}
