package transfer

import (
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/codephrase"
	"github.com/schollz/croc/v11/src/croc"
)

func TestParseInvite(t *testing.T) {
	code, err := codephrase.Generate()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []Invite{{Code: code}, {Code: code, Relay: "relay.example.com:9009"}} {
		got, err := ParseInvite("  " + in.String() + "\n")
		if err != nil || got != in {
			t.Errorf("ParseInvite(%q) = %+v, %v", in, got, err)
		}
	}
	if got, err := ParseInvite(" " + code + " "); err != nil || got.Code != code {
		t.Errorf("a plain code gave %+v, %v", got, err)
	}
	for _, bad := range []string{
		"", "hello", "https://getcroc.com/", "https://getcroc.com/?code=x",
		"https://example.com/?code=" + code, "file:///?code=" + code,
		"https://getcroc.com/?code=" + code + "&relay=not+an+address",
	} {
		if got, err := ParseInvite(bad); err == nil {
			t.Errorf("ParseInvite(%q) = %+v, want an error", bad, got)
		}
	}
}

func TestNormalizeRelay(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		" relay.example.com ":    "relay.example.com:9009",
		"relay.example.com:1234": "relay.example.com:1234",
		"203.0.113.7":            "203.0.113.7:9009",
		"2001:db8::1":            "[2001:db8::1]:9009",
		"[2001:db8::1]:80":       "[2001:db8::1]:80",
	} {
		if got, err := NormalizeRelay(in); err != nil || got != want {
			t.Errorf("NormalizeRelay(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"https://relay.example.com", "a b", "relay.example.com:port"} {
		if got, err := NormalizeRelay(bad); err == nil {
			t.Errorf("NormalizeRelay(%q) = %q, want an error", bad, got)
		}
	}
}

func TestExposesAddress(t *testing.T) {
	for relay, want := range map[string]bool{
		"relay.example.com:9009":  false,
		"203.0.113.7:9009":        false,
		"[2606:4700::1111]:9009":  false,
		"192.168.1.4:9009":        true,
		"127.0.0.1:9009":          true,
		"[::1]:9009":              true,
		"[::ffff:10.0.0.1]:9009":  true,
		"localhost:9009":          true,
		"nas.local:9009":          true,
		"abcdefghijkl.ONION:9009": true,
	} {
		if got := exposesAddress(relay); got != want {
			t.Errorf("exposesAddress(%q) = %v, want %v", relay, got, want)
		}
	}
}

func TestMeter(t *testing.T) {
	files := []croc.FileInfo{{Name: "a", Size: 100}, {Name: "b", Size: 300}}
	start := time.Now()
	var m meter
	if p := m.read(files, 0, 50, start); p.Done != 50 || p.Total != 400 || p.File != "a" {
		t.Errorf("first reading: %+v", p)
	}
	if p := m.read(files, 1, 100, start.Add(time.Second)); p.Done != 200 || p.File != "b" || p.Speed != 150 {
		t.Errorf("second reading: %+v", p)
	}
	if p := m.read(files, 1, 999, start.Add(2*time.Second)); p.Done != 400 {
		t.Errorf("a reading past the end: %+v", p)
	}
}
