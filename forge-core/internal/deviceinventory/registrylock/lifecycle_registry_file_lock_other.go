//go:build !unix || aix || solaris

// Package registrylock owns the retained private lock file used by registry CAS adapters.
package registrylock

import (
	"errors"
	"io"
)

// Unsupported hosts keep the candidate adapter buildable but refuse writes:
// silently dropping the inter-process CAS lock would make the persistence
// guarantee platform-dependent.
type lifecycleRegistryFileLock struct{}

var errLifecycleRegistryFileLockUnsupported = errors.New("lifecycle registry file CAS lock is unsupported on this host")

// Acquire serializes registry reads and replacements without removing the lock inode.
func Acquire(string) (io.Closer, error) {
	return lifecycleRegistryFileLock{}, errLifecycleRegistryFileLockUnsupported
}

func (lifecycleRegistryFileLock) Close() error { return nil }
