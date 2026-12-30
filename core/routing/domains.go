package routing

import (
	"errors"
	"strings"

	"golang.org/x/net/idna"
)

var errNotADomain = errors.New("not an IP address, network or domain")

// ParseDomain reads a domain such as example.com, *.example.com, or an address
// copied from the browser. It always includes everything below it. A top-level
// domain needs a dot in front, as in .lan, because it is more likely a mistake.
func ParseDomain(s string) (string, error) {
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s, _, _ = strings.Cut(rest, "/")
		s, _, _ = strings.Cut(s, ":")
	}
	s, wildcard := strings.CutPrefix(s, "*")
	s, dot := strings.CutPrefix(s, ".")
	if wildcard && !dot {
		return "", errNotADomain
	}
	name, err := idna.Punycode.ToASCII(strings.ToLower(strings.TrimSuffix(s, ".")))
	if err != nil || len(name) > 253 {
		return "", errNotADomain
	}
	labels := strings.Split(name, ".")
	if len(labels) == 1 && !dot {
		return "", errNotADomain
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return "", errNotADomain
		}
	}
	// Otherwise a mistyped IP address would count as a domain.
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return "", errNotADomain
	}
	return name, nil
}

// FormatDomain writes a domain so that ParseDomain can read it.
func FormatDomain(name string) string {
	if !strings.Contains(name, ".") {
		return "." + name
	}
	return name
}

// AddDomain sends a domain and everything below it to target. If the domain is
// already there, the first target stays.
func (t *Table) AddDomain(name, target string) {
	if t.domains == nil {
		t.domains = map[string]string{}
	}
	if _, ok := t.domains[name]; !ok {
		t.domains[name] = target
	}
}

// HasDomains reports whether the names of servers matter.
func (t *Table) HasDomains() bool {
	return len(t.domains) > 0
}

// LookupDomain returns the most specific domain that contains name, and its target.
func (t *Table) LookupDomain(name string) (domain, target string, ok bool) {
	for name != "" {
		if target, ok = t.domains[name]; ok {
			return name, target, true
		}
		_, name, _ = strings.Cut(name, ".")
	}
	return "", "", false
}
