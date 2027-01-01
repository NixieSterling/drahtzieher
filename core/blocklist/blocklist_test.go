package blocklist

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func read(t *testing.T, text string) *List {
	t.Helper()
	l, err := Read("test", strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestFormats(t *testing.T) {
	l := read(t, `# Title: Test
! comment
[Adblock Plus]
plain.example
Upper.Example.
*.wildcard.example
||adblock.example^
0.0.0.0 hosts.example second.example # comment
127.0.0.1 localhost localhost.localdomain
::1 localhost
trailing.example # comment

plain.example
||options.example^$third-party
192.0.2.1
`)
	if l.Len() != 7 || l.Skipped != 2 {
		t.Errorf("%d entries, %d skipped", l.Len(), l.Skipped)
	}
	f := &Filter{Lists: []*List{l}}
	for _, name := range []string{"plain", "upper", "wildcard", "adblock", "hosts", "second", "trailing", "a.b.wildcard"} {
		if f.Match(name+".example") != "test" {
			t.Errorf("%s.example is not blocked", name)
		}
	}
	for _, name := range []string{"", "example", "notplain.example", "plain.example.org", "options.example", "localhost", "localhost.localdomain"} {
		if got := f.Match(name); got != "" {
			t.Errorf("%q is blocked by %s", name, got)
		}
	}
}

func TestRejectsOtherFiles(t *testing.T) {
	for _, text := range []string{
		"", "# only a comment", "<!DOCTYPE html>\n<html>\n<body>\nerror\n</body>", "404: Not Found",
		"192.0.2.1\n192.0.2.2", strings.Repeat("x", 100_000),
	} {
		if _, err := Read("test", strings.NewReader(text)); !errors.Is(err, ErrNoList) {
			t.Errorf("%.20q: %v", text, err)
		}
	}
}

func TestExceptionsWin(t *testing.T) {
	f := &Filter{
		Lists:   []*List{New(Own, []string{"own.example"}), New("big", []string{"example", "own.example"})},
		Allowed: []string{"good.example"},
	}
	for name, want := range map[string]string{
		"good.example": "", "www.good.example": "", "notgood.example": "big", "own.example": Own,
		"use-application-dns.net": Firefox, "www.example.org": "",
	} {
		if got := f.Match(name); got != want {
			t.Errorf("Match(%q) = %q, want %q", name, got, want)
		}
	}
	f.Allowed = append(f.Allowed, "use-application-dns.net")
	if f.Match("use-application-dns.net") != "" {
		t.Error("no exception for Firefox")
	}
}

func TestNormal(t *testing.T) {
	for name, want := range map[string]bool{
		"example.com": true, "zip": true, "_dmarc.a-b.example": true, "1.example": true,
		"": false, ".": false, "a..b": false, ".a": false, "a.": false, "A.example": false, "1.2.3.4": false,
		"ä.example": false, strings.Repeat("a", 64) + ".example": false,
	} {
		if Normal(name) != want {
			t.Errorf("Normal(%q) = %v", name, !want)
		}
	}
}

func BenchmarkRead(b *testing.B) {
	var text strings.Builder
	for i := range 250_000 {
		fmt.Fprintf(&text, "tracker%d.example.com\n", i)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Read("big", strings.NewReader(text.String())); err != nil {
			b.Fatal(err)
		}
	}
}
