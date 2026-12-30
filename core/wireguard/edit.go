package wireguard

import (
	"errors"
	"net/netip"
	"strings"
)

// AllowNetwork adds network to AllowedIPs in the text of a configuration and
// leaves everything else as it is.
func AllowNetwork(text string, network netip.Prefix) (string, error) {
	cfg, err := ParseConfig(text)
	if err != nil {
		return "", err
	}
	if cfg.AcceptsNetwork(network) {
		return text, nil
	}
	if len(cfg.Peers) != 1 {
		return "", errors.New("the tunnel has several servers, so choose the right [Peer] in the editor")
	}
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		setting, comment, hasComment := strings.Cut(line, "#")
		name, _, ok := strings.Cut(setting, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), "allowedips") {
			continue
		}
		value := strings.TrimRight(setting, " \t\r\n")
		rest := setting[len(value):]
		if hasComment {
			rest += "#" + comment
		}
		separator := ", "
		if strings.HasSuffix(value, "=") {
			separator = " "
		}
		lines[i] = value + separator + network.String() + rest
		return strings.Join(lines, ""), nil
	}
	return "", errors.New("AllowedIPs is missing")
}
