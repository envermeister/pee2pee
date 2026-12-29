package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/envermeister/pee2pee/internal/transfer"
)

// TestRealTransfer moves real bytes with croc, against the croc command line on
// the host, through a relay on 127.0.0.1:9009. tool/phonecheck.sh runs the other
// side and passes REAL_DIR. It sends a message with a random code, which it
// leaves in REAL_DIR/code for the host, then receives REAL_DIR/payload.bin with
// a fixed code.
func TestRealTransfer(t *testing.T) {
	dir := os.Getenv("REAL_DIR")
	if dir == "" {
		t.Skip("run tool/phonecheck.sh")
	}
	cache := t.TempDir()
	cfg := transfer.Config{Relay: "127.0.0.1:9009", CacheDir: cache}
	const message = "hello from the phone"
	sent := make(chan error, 1)
	go func() {
		_, err := transfer.Send(context.Background(), nil, message, cfg, transfer.Handler{
			Invite: func(in transfer.Invite) {
				if err := os.WriteFile(filepath.Join(dir, "code"), []byte(in.Code), 0o600); err != nil {
					t.Error(err)
				}
			},
		})
		sent <- err
	}()
	select {
	case err := <-sent:
		if err != nil {
			t.Fatalf("send: %v", err)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("sending timed out")
	}

	out := filepath.Join(t.TempDir(), "received")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := transfer.Receive(ctx, transfer.Invite{Code: "river-apple-stone"}, out, cfg, transfer.Handler{
		Offer: func(context.Context, transfer.Offer) bool { return true },
	})
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	if res.Text != "" || len(res.Files) != 1 {
		t.Fatalf("received %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(out, "payload.bin"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(dir, "payload.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("payload differs: %d of %d bytes", len(got), len(want))
	}
}
