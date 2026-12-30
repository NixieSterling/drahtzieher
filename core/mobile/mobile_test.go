package mobile

import (
	"io"
	"regexp"
	"testing"
)

func TestVersionIsSemantic(t *testing.T) {
	if got := Version(); !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(got) {
		t.Errorf("Version() = %q, want X.Y.Z", got)
	}
}

func TestParseAddrs(t *testing.T) {
	got, err := parseAddrs("192.0.2.1,2001:db8::1")
	if err != nil || len(got) != 2 || got[1].String() != "2001:db8::1" {
		t.Errorf("parseAddrs() = %v, %v", got, err)
	}
	if got, err := parseAddrs(""); err != nil || len(got) != 0 {
		t.Errorf("parseAddrs of empty list = %v, %v", got, err)
	}
	if _, err := parseAddrs("router.local"); err == nil {
		t.Error("parseAddrs accepted a host name")
	}
}

func TestNormalizeDNS(t *testing.T) {
	for input, want := range map[string]string{
		"":                              "",
		" 9.9.9.9 ":                     "9.9.9.9",
		"9.9.9.9; 1.1.1.1\n2620:fe::fe": "9.9.9.9,1.1.1.1,2620:fe::fe",
	} {
		if got, err := NormalizeDNS(input); err != nil || got != want {
			t.Errorf("NormalizeDNS(%q) = %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"dns.quad9.net", "9.9.9", "0.0.0.0", "127.0.0.1", DNSAddress} {
		if got, err := NormalizeDNS(input); err == nil {
			t.Errorf("NormalizeDNS(%q) = %q, want an error", input, got)
		}
	}
}

// idleDevice is a VPN device without any packets.
type idleDevice struct{ closed chan struct{} }

func (d idleDevice) Read([]byte) (int, error)    { <-d.closed; return 0, io.EOF }
func (d idleDevice) Write(b []byte) (int, error) { return len(b), nil }
func (d idleDevice) Close() error                { close(d.closed); return nil }

func TestDNSPriority(t *testing.T) {
	const tunnel = `[Interface]
PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=
Address = 10.9.0.2/32
DNS = 10.9.0.1
[Peer]
PublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=
AllowedIPs = 0.0.0.0/0
Endpoint = 127.0.0.1:9`
	for config, automatic := range map[string]string{"": "192.0.2.53", tunnel: "10.9.0.1"} {
		setup := NewSetup()
		if config != "" {
			if err := setup.AddTunnel("Home", config); err != nil {
				t.Fatal(err)
			}
			setup.Select("Home")
		}
		e, err := start(idleDevice{make(chan struct{})}, setup, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		e.SetNetworkDNS("192.0.2.53")
		if got := e.DNSStatus().Servers; got != automatic {
			t.Errorf("automatic: %s, want %s", got, automatic)
		}
		if e.SetNetworkDNS(DNSAddress) == nil {
			t.Error("accepted our own DNS address")
		}
		e.SetCustomDNS("9.9.9.9")
		e.SetNetworkDNS("192.0.2.54")
		if got := e.DNSStatus().Servers; got != "9.9.9.9" {
			t.Errorf("custom: %s", got)
		}
		e.SetCustomDNS("")
		if got := e.DNSStatus().Servers; got == "9.9.9.9" {
			t.Error("custom servers still in use")
		}
		e.Stop()
	}
}
