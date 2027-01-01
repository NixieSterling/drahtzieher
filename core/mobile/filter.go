package mobile

import (
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/NixieSterling/drahtzieher/core/blocklist"
)

// Values of Connection.List that are not the name of a Blocklist.
const (
	// ListOwn are the domains added with Filter.Block.
	ListOwn = blocklist.Own
	// ListFirefox keeps Firefox from using its own DNS servers.
	ListFirefox = blocklist.Firefox
)

// Blocklist is a list of domains in memory. It can be part of several filters.
type Blocklist struct {
	// Entries is the number of different domains.
	Entries int
	// Skipped is the number of lines that could not be used.
	Skipped int

	list *blocklist.List
}

// ReadBlocklist reads a file with domains, for which Connection.List will
// contain the given name. This takes a moment for large files.
func ReadBlocklist(name, path string) (*Blocklist, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	list, err := blocklist.Read(name, file)
	if err != nil {
		return nil, err
	}
	return &Blocklist{Entries: list.Len(), Skipped: list.Skipped, list: list}, nil
}

// Filter decides which names apps can look up. Changes have no effect on a
// running engine until they are passed to Engine.SetFilter.
type Filter struct {
	lists          []*blocklist.List
	blocked, allow []string
}

// NewFilter returns a filter without lists.
func NewFilter() *Filter {
	return &Filter{}
}

// AddList blocks all domains on a list and everything below them.
func (f *Filter) AddList(list *Blocklist) {
	f.lists = append(f.lists, list.list)
}

// Block blocks a domain and everything below it.
func (f *Filter) Block(domain string) error {
	domain, err := NormalizeDomain(domain)
	if err == nil {
		f.blocked = append(f.blocked, domain)
	}
	return err
}

// Allow makes an exception for a domain and everything below it. Exceptions
// always win.
func (f *Filter) Allow(domain string) error {
	domain, err := NormalizeDomain(domain)
	if err == nil {
		f.allow = append(f.allow, domain)
	}
	return err
}

// SetFilter replaces the filter. Without one, all names are allowed. Open
// connections continue.
func (e *Engine) SetFilter(filter *Filter) {
	if filter == nil {
		e.engine.SetFilter(nil)
		return
	}
	own := blocklist.New(blocklist.Own, filter.blocked)
	e.engine.SetFilter(&blocklist.Filter{
		Lists:   append([]*blocklist.List{own}, filter.lists...),
		Allowed: slices.Clone(filter.allow),
	})
}

// NormalizeDomain checks a domain typed by the user. Web addresses are fine, too.
// Letters such as ä must already be encoded.
func NormalizeDomain(input string) (string, error) {
	domain := strings.TrimSpace(input)
	if strings.Contains(domain, "://") {
		address, err := url.Parse(domain)
		if err != nil {
			return "", errNoDomain
		}
		domain = address.Hostname()
	}
	domain = strings.TrimSuffix(strings.TrimPrefix(domain, "*."), ".")
	if domain = strings.ToLower(domain); !blocklist.Normal(domain) {
		return "", errNoDomain
	}
	return domain, nil
}

var errNoDomain = errors.New("this is not a domain, such as example.com")
