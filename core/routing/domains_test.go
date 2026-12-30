package routing

import "testing"

func TestParseDomain(t *testing.T) {
	for input, want := range map[string]string{
		"Example.com": "example.com", "*.example.com": "example.com", ".example.com.": "example.com", ".lan": "lan", "*.lan": "lan",
		"https://www.example.com:8443/a?b=c": "www.example.com", "müller.de": "xn--mller-kva.de", "_dmarc.a-b.de": "_dmarc.a-b.de",
	} {
		got, err := ParseDomain(input)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v", input, got, err)
		}
		if again, err := ParseDomain(FormatDomain(got)); err != nil || again != got {
			t.Errorf("%s does not survive storage: %q, %v", got, again, err)
		}
	}
	for _, input := range []string{"", "nas", ".", "*", "*example.com", "a..b", "10.0.0", "1.2.3.4.5", "10.0.0.0/33", "a b.com", "a/b.com", "a\tb.com"} {
		if got, err := ParseDomain(input); err == nil {
			t.Errorf("%q accepted as %q", input, got)
		}
	}
}

func TestMostSpecificDomainWins(t *testing.T) {
	var table Table
	if table.HasDomains() {
		t.Error("an empty table has domains")
	}
	for _, r := range [][2]string{{"example.com", "wide"}, {"www.example.com", "narrow"}, {"example.com", "too late"}, {"lan", "home"}} {
		table.AddDomain(r[0], r[1])
	}
	table = table.Clone()
	for name, want := range map[string]string{
		"example.com": "wide", "a.b.example.com": "wide", "www.example.com": "narrow", "x.www.example.com": "narrow",
		"nas.lan": "home", "notexample.com": "", "com": "", "wlan": "", "": "",
	} {
		if _, got, ok := table.LookupDomain(name); got != want || ok != (want != "") {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
