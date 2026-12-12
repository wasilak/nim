package resource

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/plist"
)

// MacOSDefaults manages keys of one macOS defaults domain.
type MacOSDefaults struct {
	BaseResource `yaml:",inline"`
	Spec         MacOSDefaultsSpec `yaml:"spec" validate:"required"`
}

// MacOSDefaultsSpec contains the domain and settings.
type MacOSDefaultsSpec struct {
	// Domain is a defaults domain (com.apple.dock, NSGlobalDomain) or the
	// path of a plist (sandboxed apps: ~/Library/Containers/<id>/Data/Library/Preferences/<id>).
	Domain string `yaml:"domain" validate:"required"`
	// CurrentHost targets the per-host domain (defaults -currentHost).
	CurrentHost bool `yaml:"currentHost,omitempty"`
	// Settings maps keys to values. bool, int, float and string are typed
	// from YAML; a plain list is an array; use {type, value} for array,
	// dict, data (base64) and date (RFC 3339).
	Settings map[string]any `yaml:"settings" validate:"required,min=1"`
	// RemoveUnmanaged deletes keys of the domain that are not listed.
	// Default false: keys not listed are never touched.
	RemoveUnmanaged bool `yaml:"removeUnmanaged,omitempty"`
}

// DefaultsItemName returns "domain:key" ("domain@currentHost:key").
func DefaultsItemName(domain string, currentHost bool, key string) string {
	if currentHost {
		domain += "@currentHost"
	}
	return domain + ":" + key
}

// ParseDefaultsItem splits an item name into domain, currentHost and key.
func ParseDefaultsItem(name string) (domain string, currentHost bool, key string) {
	domain, key, _ = strings.Cut(name, ":")
	if d, ok := strings.CutSuffix(domain, "@currentHost"); ok {
		return d, true, key
	}
	return domain, false, key
}

// Validate implements Resource.Validate.
func (r MacOSDefaults) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	if strings.Contains(r.Spec.Domain, ":") {
		return fmt.Errorf("MacOSDefaults %q: domain must not contain ':'", r.Metadata.Name)
	}
	for k, v := range r.Spec.Settings {
		if _, err := NormalizeDefaultsValue(v); err != nil {
			return fmt.Errorf("MacOSDefaults %q: %s: %w", r.Metadata.Name, k, err)
		}
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// DefaultsDomain returns the domain with ~ expanded (plist path domains).
func (s MacOSDefaultsSpec) DefaultsDomain() string { return expandTilde(s.Domain) }

// ToGroup implements Resource.ToGroup: one item per key.
func (r MacOSDefaults) ToGroup() ResourceGroup[any] {
	keys := make([]string, 0, len(r.Spec.Settings))
	for k := range r.Spec.Settings {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	items := make([]ResourceItem, 0, len(keys))
	for _, k := range keys {
		items = append(items, ResourceItem{Name: DefaultsItemName(r.Spec.DefaultsDomain(), r.Spec.CurrentHost, k)})
	}
	return ResourceGroup[any]{Kind: r.Kind, Name: r.Metadata.Name, Items: items, RawSpec: r.Spec}
}

// NormalizeDefaultsValue converts a YAML value into the plist value type:
// bool, int64, float64, string, []any, map[string]any, plist.Data, time.Time.
func NormalizeDefaultsValue(v any) (any, error) {
	return normalizeDefaults(v, false)
}

func normalizeDefaults(v any, nested bool) (any, error) {
	switch t := v.(type) {
	case bool, string, float64, int64:
		return t, nil
	case int:
		return int64(t), nil
	case uint64:
		return int64(t), nil
	case []any:
		out := make([]any, 0, len(t))
		for _, e := range t {
			n, err := normalizeDefaults(e, true)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		}
		return out, nil
	case map[string]any:
		typ, hasType := t["type"].(string)
		val, hasValue := t["value"]
		if hasType && hasValue && len(t) == 2 {
			return typedDefaults(typ, val)
		}
		if !nested {
			return nil, fmt.Errorf("a map value needs the explicit form {type: dict, value: {...}}")
		}
		out := make(map[string]any, len(t))
		for k, e := range t {
			n, err := normalizeDefaults(e, true)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
		return out, nil
	case nil:
		return nil, fmt.Errorf("missing value")
	}
	return nil, fmt.Errorf("unsupported value type %T", v)
}

// typedDefaults converts an explicit {type, value} pair.
func typedDefaults(typ string, val any) (any, error) {
	switch typ {
	case "array":
		list, ok := val.([]any)
		if !ok {
			return nil, fmt.Errorf("type array needs a list value")
		}
		return normalizeDefaults(list, true)
	case "dict":
		m, ok := val.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("type dict needs a map value")
		}
		return normalizeDefaults(m, true)
	case "data":
		s, ok := val.(string)
		if !ok {
			return nil, fmt.Errorf("type data needs a base64 string")
		}
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, fmt.Errorf("type data: %w", err)
		}
		return plist.Data(b), nil
	case "date":
		s, ok := val.(string)
		if !ok {
			return nil, fmt.Errorf("type date needs an RFC 3339 string")
		}
		return time.Parse(time.RFC3339, s)
	case "bool", "int", "float", "string":
		n, err := normalizeDefaults(val, true)
		if err != nil {
			return nil, err
		}
		switch typ {
		case "float":
			if i, ok := n.(int64); ok {
				return float64(i), nil
			}
		case "string":
			return fmt.Sprint(n), nil
		}
		return n, nil
	}
	return nil, fmt.Errorf("unknown type %q (array, dict, data, date, bool, int, float, string)", typ)
}
