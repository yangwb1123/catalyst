package proposalboundgrantrequestcontract

import (
	"bytes"
	"fmt"
	"net"
	"path"
	"strings"
)

func scopeString(parent map[string]any, key string) (string, error) {
	value, ok := parent[key].(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return value, nil
}

func scopeInt(parent map[string]any, key string) (int64, error) {
	value, ok := parent[key].(int64)
	if !ok {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return value, nil
}

func scopeArray(parent map[string]any, key string) ([]any, error) {
	value, ok := parent[key].([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an array", key)
	}
	return value, nil
}

func scopeText(value, label string, maximum int) error {
	if value == "" || len(value) > maximum {
		return fmt.Errorf("%s byte length must be 1..%d", label, maximum)
	}
	return validateString(value)
}

func scopeEnum(value, label string, allowed ...string) error {
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return fmt.Errorf("%s has unsupported value %q", label, value)
}

func scopeBoundedInt(value int64, label string, minimum, maximum int64) error {
	if value < minimum || value > maximum {
		return fmt.Errorf("%s must be in %d..%d", label, minimum, maximum)
	}
	return nil
}

func scopeLiteral(parent map[string]any, key, expected string) error {
	value, err := scopeString(parent, key)
	if err != nil || value != expected {
		return fmt.Errorf("%s must equal %q", key, expected)
	}
	return nil
}

func scopeCanonicalPath(value, label string, allowRoot bool) error {
	if err := scopeText(value, label, 4096); err != nil {
		return err
	}
	if strings.Contains(value, "\\") || strings.HasPrefix(value, "/") ||
		strings.HasSuffix(value, "/") || strings.ContainsAny(value, "*?[]{}") {
		return fmt.Errorf("%s is not a canonical repo-relative path", label)
	}
	if value == "." {
		if allowRoot {
			return nil
		}
		return fmt.Errorf("%s cannot name the repository root", label)
	}
	if path.Clean(value) != value {
		return fmt.Errorf("%s is not a canonical repo-relative path", label)
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("%s has an unsafe path segment", label)
		}
	}
	return nil
}

func scopeHost(value, kind string) error {
	if err := scopeText(value, "network host", 253); err != nil {
		return err
	}
	switch kind {
	case "ipv4":
		parsed := net.ParseIP(value)
		if parsed == nil || parsed.To4() == nil || parsed.String() != value {
			return fmt.Errorf("network host is not canonical IPv4")
		}
	case "ipv6":
		parsed := net.ParseIP(value)
		if parsed == nil || parsed.To4() != nil || parsed.String() != value {
			return fmt.Errorf("network host is not canonical lowercase IPv6")
		}
	case "dns":
		return scopeDNSHost(value)
	default:
		return fmt.Errorf("network host_kind is unsupported")
	}
	return nil
}

func scopeDNSHost(value string) error {
	parsed := net.ParseIP(value)
	if parsed != nil && parsed.To4() != nil && parsed.String() == value {
		return fmt.Errorf("network DNS host cannot be a canonical IPv4 literal")
	}
	if value != strings.ToLower(value) || strings.HasSuffix(value, ".") || strings.Contains(value, "*") {
		return fmt.Errorf("network host is not canonical DNS")
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return fmt.Errorf("network host is not canonical DNS")
		}
		for _, character := range []byte(label) {
			if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
				return fmt.Errorf("network host is not canonical DNS")
			}
		}
	}
	return nil
}

func validateSortedScopeMaps(values []map[string]any,
	key func(map[string]any) ([]byte, error)) error {
	var previous []byte
	for index, value := range values {
		current, err := key(value)
		if err != nil {
			return err
		}
		if index > 0 && bytes.Compare(previous, current) >= 0 {
			return fmt.Errorf("items must be strictly sorted and unique")
		}
		previous = append(previous[:0], current...)
	}
	return nil
}

func scopeResourceSortKey(node map[string]any) ([]byte, error) {
	kind, err := scopeString(node, "scope_kind")
	if err != nil {
		return nil, err
	}
	canonical, err := canonicalBytes(node, maxRequestBytes)
	if err != nil {
		return nil, err
	}
	return bytes.Join([][]byte{[]byte(kind), canonical}, []byte{0}), nil
}
