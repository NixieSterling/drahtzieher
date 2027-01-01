package mobile

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownload(t *testing.T) {
	body := "a.example\nb.example\n"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/insecure":
			http.Redirect(w, r, "http://127.0.0.1:9/", http.StatusFound)
		case r.URL.Path != "/list":
			http.NotFound(w, r)
		case r.Header.Get("If-None-Match") == `"1"`:
			w.WriteHeader(http.StatusNotModified)
		default:
			w.Header().Set("ETag", `"1"`)
			w.Write([]byte(body))
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "list")
	get := func(address, etag string) (*Download, error) {
		return download(&http.Transport{TLSClientConfig: &tls.Config{RootCAs: server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}}, address, path, etag)
	}
	content := func() string {
		b, _ := os.ReadFile(path)
		return string(b)
	}

	// Without a file, the old version does not count.
	if d, err := get(server.URL+"/list", `"1"`); err != nil || !d.Changed || d.ETag != `"1"` || content() != body {
		t.Fatalf("%+v, %v, %q", d, err, content())
	}
	if d, err := get(server.URL+"/list", `"1"`); err != nil || d.Changed || d.ETag != `"1"` {
		t.Errorf("unchanged: %+v, %v", d, err)
	}
	good := body
	body = "<html>\n<body>\nPlease log in\n"
	for _, address := range []string{
		server.URL + "/list", server.URL + "/missing", server.URL + "/insecure", strings.Replace(server.URL, "https", "http", 1) + "/list", "list", "",
	} {
		if d, err := get(address, ""); err == nil {
			t.Errorf("%s: %+v", address, d)
		}
		if content() != good {
			t.Errorf("%s: replaced the good list", address)
		}
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("left over: %v", files)
	}
}

func TestDownloadFollowsRules(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	rules := NewRules()
	e, err := start(idleDevice{make(chan struct{})}, nil, rules, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	c, err := e.dialLikeApps(context.Background(), "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	rules.SetOthers(ActionBlock)
	e.SetRules(rules)
	if c, err := e.dialLikeApps(context.Background(), "tcp", l.Addr().String()); err == nil {
		c.Close()
		t.Error("connected although other apps are blocked")
	}
}

// The app bypasses the VPN, so nothing but this keeps downloads in the tunnel.
func TestDownloadStaysInTunnel(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	setup := NewSetup()
	if err := setup.AddTunnel("Home", `[Interface]
PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=
Address = 10.9.0.2/32
[Peer]
PublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=
AllowedIPs = 0.0.0.0/0
Endpoint = 127.0.0.1:9`); err != nil {
		t.Fatal(err)
	}
	setup.Select("Home")
	e, err := start(idleDevice{make(chan struct{})}, setup, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if c, err := e.dialLikeApps(ctx, "tcp", l.Addr().String()); err == nil {
		c.Close()
		t.Error("the connection went past the tunnel, which has no contact to its server")
	}
}
