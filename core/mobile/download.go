package mobile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/NixieSterling/drahtzieher/core/blocklist"
	"github.com/NixieSterling/drahtzieher/core/engine"
)

const (
	maxDownload     = 50 << 20
	downloadTimeout = 5 * time.Minute
	// How long to wait for one address of a server before trying the next.
	dialTimeout = 10 * time.Second
)

// Download is the result of downloading a list.
type Download struct {
	// Changed is false if the file is already up to date.
	Changed bool
	// ETag identifies this version of the file for the next download.
	ETag string
}

// DownloadBlocklist downloads a list to path, without any tunnel. If there is a
// file already, etag should be from its download. It stays if anything fails.
func DownloadBlocklist(address, path, etag string) (*Download, error) {
	return download(&http.Transport{}, address, path, etag)
}

// DownloadBlocklist works like the function, but the connection takes the way of
// apps without a rule. The app itself bypasses the VPN, so it cannot do that.
func (e *Engine) DownloadBlocklist(address, path, etag string) (*Download, error) {
	return download(&http.Transport{DialContext: e.dialLikeApps}, address, path, etag)
}

func (e *Engine) dialLikeApps(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addrs, err := e.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, addr := range addrs {
		var conn net.Conn
		way, _ := e.decide(engine.UnknownOwner, addr.Unmap())
		attempt, cancel := context.WithTimeout(ctx, dialTimeout)
		conn, err = way.DialContext(attempt, network, net.JoinHostPort(addr.Unmap().String(), port))
		cancel()
		if err == nil {
			return conn, nil
		}
	}
	return nil, err
}

// lookup asks the same DNS servers as the apps, but without the filter.
func (e *Engine) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	var attempt atomic.Uint32
	resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		e.dnsMu.Lock()
		r := e.chooseDNS()
		e.dnsMu.Unlock()
		if len(r.Servers) == 0 {
			return nil, errors.New("no DNS server available")
		}
		server := r.Servers[int(attempt.Add(1)-1)%len(r.Servers)]
		return r.Dialer.DialContext(ctx, network, netip.AddrPortFrom(server, 53).String())
	}}
	return resolver.LookupNetIP(ctx, "ip", host)
}

// CheckListAddress reports what is wrong with the address of a list.
func CheckListAddress(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return errors.New("this is not a web address")
	}
	return onlyHTTPS(u)
}

func onlyHTTPS(u *url.URL) error {
	if u.Scheme != "https" {
		return errors.New("only addresses with https:// are allowed")
	}
	return nil
}

func download(transport *http.Transport, address, path, etag string) (*Download, error) {
	if err := CheckListAddress(address); err != nil {
		return nil, err
	}
	defer transport.CloseIdleConnections()
	client := http.Client{
		Transport: transport,
		Timeout:   downloadTimeout,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return onlyHTTPS(r.URL)
		},
	}
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err == nil && etag != "" {
		request.Header.Set("If-None-Match", etag)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified:
		return &Download{ETag: etag}, nil
	default:
		return nil, fmt.Errorf("the server answered: %s", response.Status)
	}
	if err := replaceList(path, response.Body); err != nil {
		return nil, err
	}
	return &Download{Changed: true, ETag: response.Header.Get("ETag")}, nil
}

// replaceList writes a list to path, but only if it is complete and usable.
func replaceList(path string, body io.Reader) error {
	temporary := path + ".new"
	file, err := os.Create(temporary)
	if err != nil {
		return err
	}
	defer os.Remove(temporary)
	defer file.Close()
	size, err := io.Copy(file, io.LimitReader(body, maxDownload+1))
	if err != nil {
		return err
	}
	if size > maxDownload {
		return errors.New("the list is larger than 50 MB")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := blocklist.Read("", file); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}
