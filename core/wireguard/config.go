// Package wireguard sends connections through a WireGuard tunnel.
package wireguard

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

const defaultMTU = 1420

// Config is a parsed WireGuard configuration file.
type Config struct {
	PrivateKey Key
	Addresses  []netip.Prefix
	DNS        []netip.Addr
	// Domains are the names that the servers in DNS are responsible for.
	Domains []string
	MTU     int
	Peers   []Peer
	// TableOff means that only explicit rules send traffic into the tunnel.
	TableOff bool
}

// Peer is a server the tunnel connects to.
type Peer struct {
	PublicKey    Key
	PresharedKey Key
	AllowedIPs   []netip.Prefix
	// Endpoint is a host name or IP address with a port.
	Endpoint  string
	Keepalive int
}

// Key is a WireGuard key. It hides its value, so keys cannot end up in logs.
type Key [32]byte

func (Key) String() string   { return "(hidden)" }
func (Key) GoString() string { return "(hidden)" }

func (k Key) hex() string { return hex.EncodeToString(k[:]) }

// Settings that only make sense for wg-quick on a computer.
var ignoredKeys = map[string]bool{
	"listenport": true, "fwmark": true, "saveconfig": true,
	"preup": true, "postup": true, "predown": true, "postdown": true,
	"includedapplications": true, "excludedapplications": true,
}

// ParseConfig reads a configuration in the format of wg-quick. Error messages
// never contain values, because those could be keys.
func ParseConfig(text string) (*Config, error) {
	c := &Config{MTU: defaultMTU}
	section := ""
	scanner := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	for number := 1; scanner.Scan(); number++ {
		line, _, _ := strings.Cut(scanner.Text(), "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(line)
			switch section {
			case "[interface]":
			case "[peer]":
				c.Peers = append(c.Peers, Peer{})
			default:
				return nil, fmt.Errorf("line %d: unknown section", number)
			}
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected \"name = value\"", number)
		}
		name, value = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)
		if ignoredKeys[name] {
			continue
		}
		var err error
		switch section {
		case "[interface]":
			err = c.set(name, value)
		case "[peer]":
			err = c.Peers[len(c.Peers)-1].set(name, value)
		default:
			err = errors.New("setting outside of a section")
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", number, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, errors.New("the file is not a WireGuard configuration")
	}
	return c, c.validate()
}

func (c *Config) set(name, value string) (err error) {
	switch name {
	case "privatekey":
		c.PrivateKey, err = parseKey(value)
	case "address":
		err = appendPrefixes(&c.Addresses, value)
	case "table":
		c.TableOff = strings.EqualFold(value, "off")
	case "mtu":
		c.MTU, err = parseNumber(value, 1280, 1500)
	case "dns":
		for _, s := range list(value) {
			if addr, err := netip.ParseAddr(s); err == nil {
				c.DNS = append(c.DNS, addr)
			} else if domain := strings.ToLower(strings.Trim(s, "~.")); domain != "" {
				c.Domains = append(c.Domains, domain)
			}
		}
	default:
		return errors.New("unknown setting in [Interface]")
	}
	return wrap(name, err)
}

func (p *Peer) set(name, value string) (err error) {
	switch name {
	case "publickey":
		p.PublicKey, err = parseKey(value)
	case "presharedkey":
		p.PresharedKey, err = parseKey(value)
	case "allowedips":
		err = appendPrefixes(&p.AllowedIPs, value)
	case "endpoint":
		p.Endpoint = value
		err = checkEndpoint(value)
	case "persistentkeepalive":
		if !strings.EqualFold(value, "off") {
			p.Keepalive, err = parseNumber(value, 0, 65535)
		}
	default:
		return errors.New("unknown setting in [Peer]")
	}
	return wrap(name, err)
}

func (c *Config) validate() error {
	switch {
	case c.PrivateKey == Key{}:
		return errors.New("PrivateKey is missing")
	case len(c.Addresses) == 0:
		return errors.New("Address is missing")
	case len(c.Peers) == 0:
		return errors.New("[Peer] section is missing")
	}
	for _, p := range c.Peers {
		switch {
		case p.PublicKey == Key{}:
			return errors.New("PublicKey is missing")
		case p.Endpoint == "":
			return errors.New("Endpoint is missing")
		case len(p.AllowedIPs) == 0:
			return errors.New("AllowedIPs is missing")
		}
	}
	return nil
}

func wrap(name string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func list(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

func parseKey(value string) (Key, error) {
	b, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(b) != len(Key{}) {
		return Key{}, errors.New("not a valid key")
	}
	return Key(b), nil
}

func parseNumber(value string, low, high int) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("must be a number from %d to %d", low, high)
	}
	return n, nil
}

func appendPrefixes(dst *[]netip.Prefix, value string) error {
	for _, s := range list(value) {
		prefix, err := netip.ParsePrefix(s)
		if err != nil {
			addr, err := netip.ParseAddr(s)
			if err != nil || addr.Zone() != "" {
				return errors.New("not a valid IP address")
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		*dst = append(*dst, prefix)
	}
	return nil
}

func checkEndpoint(value string) error {
	host, port, err := net.SplitHostPort(value)
	if err != nil || host == "" {
		return errors.New("must be host:port")
	}
	_, err = parseNumber(port, 1, 65535)
	return err
}
