// Package blocklist decides which names apps must not look up.
package blocklist

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"net/netip"
	"slices"
	"strings"
)

// Names of lists that are not files.
const (
	// Own are the domains the user has blocked.
	Own = "*own"
	// Firefox is the name Firefox looks up to find out whether it may use its own
	// DNS servers, which would bypass the filter.
	Firefox = "*firefox"
)

const firefoxName = "use-application-dns.net"

// List contains domains. Each one stands for everything below it, too.
type List struct {
	Name string
	// Skipped counts the lines that are neither a domain nor a comment.
	Skipped int

	// Hashes need far less memory than the names. With 64 bits, even a million
	// entries practically never match a wrong name.
	hashes []uint64
}

var seed = maphash.MakeSeed()

// ErrNoList means that a file is something else, such as an error page.
var ErrNoList = errors.New("this is not a list of domains")

// Read reads a list. Each line may be a domain, *.domain, ||domain^ or an
// address followed by domains, as in a hosts file.
func Read(name string, r io.Reader) (*List, error) {
	l := &List{Name: name}
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) == 0 || strings.IndexByte("#![;", line[0]) >= 0 {
			continue
		}
		if !l.addLine(line) {
			l.Skipped++
		}
	}
	if err := lines.Err(); errors.Is(err, bufio.ErrTooLong) {
		return nil, ErrNoList
	} else if err != nil {
		return nil, fmt.Errorf("read list: %w", err)
	}
	if len(l.hashes) <= l.Skipped {
		return nil, ErrNoList
	}
	l.finish()
	return l, nil
}

// New returns a list with the given domains. They must be normal, see [Normal].
func New(name string, domains []string) *List {
	l := &List{Name: name}
	for _, d := range domains {
		l.hashes = append(l.hashes, maphash.String(seed, d))
	}
	l.finish()
	return l
}

func (l *List) finish() {
	slices.Sort(l.hashes)
	l.hashes = slices.Clip(slices.Compact(l.hashes))
}

// Len returns the number of different domains.
func (l *List) Len() int {
	return len(l.hashes)
}

func (l *List) addLine(line []byte) bool {
	line, _, _ = bytes.Cut(line, []byte("#"))
	fields := bytes.Fields(line)
	if len(fields) == 1 {
		domain := fields[0]
		if rest, ok := bytes.CutPrefix(domain, []byte("||")); ok {
			if domain, ok = bytes.CutSuffix(rest, []byte("^")); !ok {
				return false
			}
		}
		return l.addDomain(bytes.TrimPrefix(domain, []byte("*.")))
	}
	if len(fields) == 0 {
		return false
	}
	if _, err := netip.ParseAddr(string(fields[0])); err != nil {
		return false
	}
	for _, name := range fields[1:] {
		// Names such as localhost are in every hosts file, but not meant to be blocked.
		if bytes.IndexByte(name, '.') > 0 && string(name) != "localhost.localdomain" {
			l.addDomain(name)
		}
	}
	return true
}

func (l *List) addDomain(domain []byte) bool {
	domain = bytes.ToLower(bytes.TrimSuffix(domain, []byte(".")))
	if !Normal(string(domain)) {
		return false
	}
	l.hashes = append(l.hashes, maphash.Bytes(seed, domain))
	return true
}

// Normal reports whether s is a domain in lower case without a dot at the end.
func Normal(s string) bool {
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	label, digits := 0, true // of the last label
	for i := range len(s) {
		switch c := s[i]; {
		case c == '.':
			if label == 0 {
				return false
			}
			label, digits = 0, true
			continue
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'z' || c == '-' || c == '_':
			digits = false
		default:
			return false
		}
		if label++; label > 63 {
			return false
		}
	}
	return label > 0 && !digits // otherwise it is an IP address
}

// contains reports whether the list has name or a domain above it.
func (l *List) contains(name string) bool {
	return anyParent(name, func(domain string) bool {
		_, found := slices.BinarySearch(l.hashes, maphash.String(seed, domain))
		return found
	})
}

// anyParent tries name and all domains above it.
func anyParent(name string, try func(string) bool) bool {
	for {
		if try(name) {
			return true
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			return false
		}
		name = name[i+1:]
	}
}

// Filter combines lists with exceptions. It must not change while in use.
type Filter struct {
	Lists []*List
	// Allowed are domains that no list can block. They must be normal.
	Allowed []string
}

// Allows reports whether name is an exception.
func (f *Filter) Allows(name string) bool {
	return anyParent(name, func(domain string) bool { return slices.Contains(f.Allowed, domain) })
}

// Match returns the name of the first list that blocks name, or nothing.
func (f *Filter) Match(name string) string {
	if name == "" || f.Allows(name) {
		return ""
	}
	for _, l := range f.Lists {
		if l.contains(name) {
			return l.Name
		}
	}
	if name == firefoxName {
		return Firefox
	}
	return ""
}
