//go:build !linux || android

package appserver

import "testing"

func TestDeviceFabricRunNamespaceEffects(t *testing.T) {
	t.Skip("not executed: the detached service trace requires Linux user/network namespaces and ptrace")
}
