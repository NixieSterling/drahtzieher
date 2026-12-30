package mobile

import (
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
