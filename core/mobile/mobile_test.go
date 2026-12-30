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
