package routing

import (
	"net/netip"
	"strings"
	"testing"
)

func TestParseNetwork(t *testing.T) {
	for input, want := range map[string]string{
		"10.0.0.0/8": "10.0.0.0/8", "192.168.1.7/24": "192.168.1.0/24", "192.0.2.1": "192.0.2.1/32",
		"2001:db8::1": "2001:db8::1/128", "2001:db8::1/64": "2001:db8::/64", "::ffff:192.0.2.1": "192.0.2.1/32",
	} {
		if got, err := ParseNetwork(input); err != nil || got.String() != want {
			t.Errorf("%s = %v, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "nas", "10.0.0", "10.0.0.0/33", "0.0.0.0/0", "::/0", "fe80::1%wlan0", "::ffff:10.0.0.0/104"} {
		if got, err := ParseNetwork(input); err == nil {
			t.Errorf("%q accepted as %v", input, got)
		}
	}
}

func TestParseList(t *testing.T) {
	list := ParseList("\ufeff10.0.0.0/8, 192.0.2.1 # office\r\n\n# comment\nwrong Example.com *.example.com 10.1.0.0/8;2001:db8::/32\n0.0.0.0/0")
	networks, bad := list.Networks, list.Bad
	if got := list.String(); got != "10.0.0.0/8,192.0.2.1,2001:db8::/32,example.com" {
		t.Errorf("list = %s", got)
	}
	if len(networks) != 3 || networks[2].String() != "2001:db8::/32" {
		t.Errorf("networks = %v", networks)
	}
	if len(bad) != 2 || bad[0].Line != 4 || bad[0].Text != "wrong" || bad[1].Line != 5 || bad[1].Err != errEverything {
		t.Errorf("bad = %+v", bad)
	}
	var many strings.Builder
	for i := range MaxEntries + 10 {
		many.WriteString(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}).String() + "\n")
	}
	if list := ParseList(many.String()); list.Len() != MaxEntries || len(list.Bad) != 1 {
		t.Errorf("%d entries, %d bad", list.Len(), len(list.Bad))
	}
}

func TestMostSpecificNetworkWins(t *testing.T) {
	var table Table
	for _, r := range [][2]string{
		{"10.0.0.0/8", "wide"}, {"10.1.2.0/24", "narrow"}, {"10.1.2.3", "host"}, {"10.1.0.0/16", "middle"},
		{"10.0.0.0/8", "too late"}, {"2001:db8::/32", "six"},
	} {
		network, err := ParseNetwork(r[0])
		if err != nil {
			t.Fatal(err)
		}
		table.Add(network, r[1])
	}
	copied := table.Clone()
	for addr, want := range map[string]string{
		"10.9.9.9": "wide", "10.1.9.9": "middle", "10.1.2.9": "narrow", "10.1.2.3": "host",
		"::ffff:10.1.2.3": "host", "2001:db8::1": "six", "11.0.0.1": "", "2001:db9::1": "", "a00::1": "",
	} {
		for _, table := range []*Table{&table, &copied} {
			if _, got, ok := table.Lookup(netip.MustParseAddr(addr)); got != want || ok != (want != "") {
				t.Errorf("%s: %q, want %q", addr, got, want)
			}
		}
	}
}
