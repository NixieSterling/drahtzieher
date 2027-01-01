package engine

import (
	"bytes"
	"net/netip"
	"strings"

	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/net/dns/dnsmessage"
)

// cleanName checks a name that came from the network before it is displayed.
func cleanName(name string) string {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if len(name) > 253 {
		return ""
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_') {
			return ""
		}
	}
	return name
}

// queryName returns the name a DNS query asks for.
func queryName(query []byte) string {
	var p dnsmessage.Parser
	if _, err := p.Start(query); err != nil {
		return ""
	}
	q, err := p.Question()
	if err != nil {
		return ""
	}
	return cleanName(q.Name.String())
}

// emptyAnswer answers a query for the addresses of a hidden protocol with "there
// are none". It returns nil for all other queries.
func emptyAnswer(query []byte, hideIPv4, hideIPv6 bool) []byte {
	if !hideIPv4 && !hideIPv6 {
		return nil
	}
	answer := reply(query)
	if answer == nil {
		return nil
	}
	if t := answer.Questions[0].Type; !(hideIPv4 && t == dnsmessage.TypeA || hideIPv6 && t == dnsmessage.TypeAAAA) {
		return nil
	}
	return pack(answer)
}

// How many seconds apps remember that a name is blocked. It is short, so that
// exceptions work soon.
const blockedTTL = 10

// noSuchName answers a query with "this name does not exist", or returns nil if
// the query is broken.
func noSuchName(query []byte) []byte {
	answer := reply(query)
	if answer == nil {
		return nil
	}
	answer.RCode = dnsmessage.RCodeNameError
	// Without this record, apps would ask again and again.
	root := dnsmessage.MustNewName(".")
	answer.Authorities = []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{Name: root, Type: dnsmessage.TypeSOA, Class: dnsmessage.ClassINET, TTL: blockedTTL},
		Body:   &dnsmessage.SOAResource{NS: root, MBox: root, Serial: 1, Refresh: 3600, Retry: 600, Expire: 86400, MinTTL: blockedTTL},
	}}
	return pack(answer)
}

// reply returns an answer without any records, or nil if the query is broken.
func reply(query []byte) *dnsmessage.Message {
	var p dnsmessage.Parser
	header, err := p.Start(query)
	if err != nil {
		return nil
	}
	q, err := p.Question()
	if err != nil {
		return nil
	}
	return &dnsmessage.Message{
		Header: dnsmessage.Header{
			ID: header.ID, Response: true, OpCode: header.OpCode,
			RecursionDesired: header.RecursionDesired, RecursionAvailable: true,
		},
		Questions: []dnsmessage.Question{q},
	}
}

func pack(m *dnsmessage.Message) []byte {
	packed, err := m.Pack()
	if err != nil {
		return nil
	}
	return packed
}

// answerAliases returns the names that the name in a DNS answer leads to.
func answerAliases(answer []byte) []string {
	var p dnsmessage.Parser
	if _, err := p.Start(answer); err != nil || p.SkipAllQuestions() != nil {
		return nil
	}
	var names []string
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			return names
		}
		if h.Type != dnsmessage.TypeCNAME {
			if p.SkipAnswer() != nil {
				return names
			}
			continue
		}
		r, err := p.CNAMEResource()
		if err != nil {
			return names
		}
		if name := cleanName(r.CNAME.String()); name != "" {
			names = append(names, name)
		}
	}
}

// answerAddrs returns the addresses in a DNS answer.
func answerAddrs(answer []byte) []netip.Addr {
	var p dnsmessage.Parser
	if _, err := p.Start(answer); err != nil || p.SkipAllQuestions() != nil {
		return nil
	}
	var addrs []netip.Addr
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			return addrs
		}
		switch h.Type {
		case dnsmessage.TypeA:
			r, err := p.AResource()
			if err != nil {
				return addrs
			}
			addrs = append(addrs, netip.AddrFrom4(r.A))
		case dnsmessage.TypeAAAA:
			r, err := p.AAAAResource()
			if err != nil {
				return addrs
			}
			addrs = append(addrs, netip.AddrFrom16(r.AAAA).Unmap())
		default:
			if p.SkipAnswer() != nil {
				return addrs
			}
		}
	}
}

// Large enough for a TLS ClientHello with post-quantum keys.
const maxSniff = 16 * 1024

// sniffer finds the server name in the first data an app sends.
type sniffer struct {
	data []byte
	done bool
}

// feed takes the next data and returns the name once it is found.
func (s *sniffer) feed(b []byte) string {
	if s.done {
		return ""
	}
	s.data = append(s.data, b[:min(len(b), maxSniff-len(s.data))]...)
	name, more := serverName(s.data)
	if !more || len(s.data) == maxSniff {
		s.done, s.data = true, nil
	}
	return name
}

// serverName reads the name from TLS or plain HTTP. more reports whether the
// data is incomplete and further data could help.
func serverName(data []byte) (name string, more bool) {
	if len(data) == 0 {
		return "", true
	}
	if data[0] == 0x16 { // TLS handshake record
		return tlsServerName(data)
	}
	if data[0] < 'A' || data[0] > 'Z' {
		return "", false
	}
	return httpHost(data)
}

func httpHost(data []byte) (string, bool) {
	head, _, complete := bytes.Cut(data, []byte("\r\n\r\n"))
	lines := strings.Split(string(head), "\r\n")
	if len(lines) > 1 && !strings.Contains(lines[0], " HTTP/1.") {
		return "", false
	}
	if !complete && len(lines) > 0 {
		lines = lines[:len(lines)-1] // the last line may be cut off
	}
	for i, line := range lines {
		key, value, ok := strings.Cut(line, ":")
		if i > 0 && ok && strings.EqualFold(key, "host") {
			host, _, _ := strings.Cut(strings.TrimSpace(value), ":")
			return cleanName(host), false
		}
	}
	return "", !complete
}

func tlsServerName(data []byte) (string, bool) {
	// The ClientHello can be spread over several records.
	var hello []byte
	complete := true
	for rest := cryptobyte.String(data); !rest.Empty(); {
		var kind uint8
		var version, size uint16
		if !rest.ReadUint8(&kind) || !rest.ReadUint16(&version) || !rest.ReadUint16(&size) {
			complete = false
			break
		}
		if kind != 0x16 {
			break
		}
		var body []byte
		if !rest.ReadBytes(&body, int(size)) {
			hello = append(hello, rest...)
			complete = false
			break
		}
		hello = append(hello, body...)
	}
	if len(hello) < 4 {
		return "", !complete
	}
	size := int(hello[1])<<16 | int(hello[2])<<8 | int(hello[3])
	if hello[0] != 1 || size > maxSniff {
		return "", false
	}
	if len(hello) < 4+size {
		return "", true
	}

	s := cryptobyte.String(hello[4 : 4+size])
	var session, ciphers, compression, extensions cryptobyte.String
	if !s.Skip(2+32) || !s.ReadUint8LengthPrefixed(&session) || !s.ReadUint16LengthPrefixed(&ciphers) ||
		!s.ReadUint8LengthPrefixed(&compression) || !s.ReadUint16LengthPrefixed(&extensions) {
		return "", false
	}
	for !extensions.Empty() {
		var kind uint16
		var body, names cryptobyte.String
		if !extensions.ReadUint16(&kind) || !extensions.ReadUint16LengthPrefixed(&body) {
			return "", false
		}
		if kind != 0 { // server_name
			continue
		}
		var nameType uint8
		var name cryptobyte.String
		if !body.ReadUint16LengthPrefixed(&names) || !names.ReadUint8(&nameType) || nameType != 0 ||
			!names.ReadUint16LengthPrefixed(&name) {
			return "", false
		}
		return cleanName(string(name)), false
	}
	return "", false
}
