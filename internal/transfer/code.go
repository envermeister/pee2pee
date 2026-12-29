package transfer

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"github.com/schollz/croc/v11/src/codephrase"
	"github.com/schollz/croc/v11/src/publicrelay"
)

const (
	webOrigin        = "https://getcroc.com"
	defaultRelayPort = "9009"
)

var errInvalidLink = errors.New("this link has no valid croc code")

// Invite is what a receiver types, pastes or scans.
type Invite struct {
	Code string
	// Relay is the sender's own relay, empty for the public ones.
	Relay string
}

// ParseInvite reads a code, with its words separated by hyphens or spaces, or
// a croc web link.
func ParseInvite(s string) (Invite, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		code := strings.Join(strings.Fields(s), "-")
		if _, err := codephrase.Parse(code); err != nil {
			return Invite{}, err
		}
		return Invite{Code: code}, nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return Invite{}, errInvalidLink
	}
	in := Invite{Code: u.Query().Get("code"), Relay: u.Query().Get("relay")}
	if _, err := codephrase.Parse(in.Code); err != nil {
		return Invite{}, errInvalidLink
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case in.Relay != "" && !publicrelay.ValidAddress(in.Relay):
		return Invite{}, errInvalidLink
	case in.Relay == "" && host != "getcroc.com" && host != "www.getcroc.com":
		// A self-hosted croc site names its relays in a script it serves.
		return Invite{}, errors.New("links to self-hosted croc sites are not supported; enter the code instead")
	}
	return in, nil
}

// String is the invite as a link any phone's camera can open, since croc's web
// client receives from it too.
func (in Invite) String() string {
	q := url.Values{"code": {in.Code}}
	if in.Relay != "" {
		q.Set("relay", in.Relay)
	}
	return webOrigin + "/?" + q.Encode()
}

// NormalizeRelay checks a relay's address and adds croc's port when it has none.
func NormalizeRelay(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", nil
	}
	if _, _, err := net.SplitHostPort(address); err != nil {
		address = net.JoinHostPort(strings.Trim(address, "[]"), defaultRelayPort)
	}
	if !publicrelay.ValidAddress(address) {
		return "", errors.New("the relay must look like relay.example.com:9009")
	}
	return address, nil
}

// exposesAddress reports whether using relay would undo hidden mode. croc
// connects to private addresses without the proxy. A relay that sees the
// connection come from a private address, as an onion service does, makes croc
// tell the other side this device's own public address instead.
func exposesAddress(relay string) bool {
	host, _, err := net.SplitHostPort(relay)
	if err != nil {
		return true
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".onion") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return !ip.IsGlobalUnicast() || ip.IsPrivate()
}
