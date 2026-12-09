package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

const (
	captureByteLimit = 32 << 20  // ADR-0070 compact production, excluding transport LF.
	sourceByteLimit  = 512 << 10 // Exact apicontractlexical JSON document limit.
)

func readCapture(path string) ([]byte, error) {
	raw, err := readRegularFile(path, captureByteLimit+1)
	if err != nil {
		return nil, err
	}
	raw, _ = bytes.CutSuffix(raw, []byte{'\n'})
	if len(raw) == 0 || len(raw) > captureByteLimit {
		return nil, fmt.Errorf("capture size is outside bounds")
	}
	if last := raw[len(raw)-1]; last == '\n' || last == '\r' {
		return nil, fmt.Errorf("capture may have only one trailing LF")
	}
	return raw, nil
}

func readSource(path string) ([]byte, error) {
	return readRegularFile(path, sourceByteLimit)
}

// The type/identity recheck catches ordinary replacement but does not isolate
// the open from a filesystem adversary between the checks.
func readRegularFile(path string, limit int) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() < 1 || before.Size() > int64(limit) {
		return nil, fmt.Errorf("input must be a nonempty regular file within %d bytes", limit)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, fmt.Errorf("input file changed before opening")
	}
	raw, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > limit {
		return nil, fmt.Errorf("input must be nonempty and within %d bytes", limit)
	}
	return raw, nil
}
