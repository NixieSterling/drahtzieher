package mobile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeDomain(t *testing.T) {
	for input, want := range map[string]string{
		" Example.com. ": "example.com", "*.example.com": "example.com", "https://ads.example.com:8443/x?y": "ads.example.com",
		"_x.example": "_x.example", "zip": "zip",
	} {
		if got, err := NormalizeDomain(input); err != nil || got != want {
			t.Errorf("NormalizeDomain(%q) = %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "*.", "192.0.2.1", "a b", "bücher.example", "example.com/path", "https://[::1]/"} {
		if got, err := NormalizeDomain(input); err == nil {
			t.Errorf("NormalizeDomain(%q) = %q, want an error", input, got)
		}
	}
}

func TestReadBlocklist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list")
	if _, err := ReadBlocklist("x", path); err == nil {
		t.Error("read a missing file")
	}
	os.WriteFile(path, []byte("# x\na.example\nb.example\n"), 0o600)
	list, err := ReadBlocklist("x", path)
	if err != nil || list.Entries != 2 {
		t.Fatalf("%+v, %v", list, err)
	}
	filter := NewFilter()
	filter.AddList(list)
	if filter.Block("own.example") != nil || filter.Allow("b.example") != nil || filter.Allow("?") == nil {
		t.Error("wrong result for own domains")
	}
	e, err := start(idleDevice{make(chan struct{})}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	e.SetFilter(filter)
	e.SetFilter(nil)
}
