package transfer

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"

	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/tcp"
)

// Reason says why a transfer ended without finishing.
type Reason string

const (
	ReasonCancelled    Reason = "cancelled"
	ReasonDeclined     Reason = "declined"     // the files were declined, or the other side cancelled
	ReasonWrongCode    Reason = "wrongCode"    // the two codes differ
	ReasonNotReady     Reason = "notReady"     // nobody is sending with this code yet
	ReasonCodeInUse    Reason = "codeInUse"    // two others already use this code
	ReasonNotVerified  Reason = "notVerified"  // someone said the words differ
	ReasonNoVerify     Reason = "noVerify"     // the other app cannot compare words
	ReasonProxy        Reason = "proxy"        // hidden mode's proxy does not answer
	ReasonHiddenRelay  Reason = "hiddenRelay"  // the relay would undo hidden mode
	ReasonRelay        Reason = "relay"        // the relay does not answer
	ReasonPassword     Reason = "password"     // the relay wants another password
	ReasonDisconnected Reason = "disconnected" // the connection dropped
	ReasonSameNames    Reason = "sameNames"    // two of the chosen items share a name
	ReasonBusy         Reason = "busy"         // the other device is in another transfer
	ReasonChecksum     Reason = "checksum"     // a received file failed its SHA-256
	ReasonOther        Reason = "other"
)

// Error is a transfer that ended without finishing.
type Error struct {
	Reason Reason
	Err    error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// ReasonOf returns why err ended a transfer.
func ReasonOf(err error) Reason {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return ReasonOther
}

// wrap gives err its reason. secured says the two sides had already proved they
// share a code.
func wrap(ctx context.Context, err error, secured bool) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	if ctx.Err() != nil {
		return &Error{ReasonCancelled, ctx.Err()}
	}
	return &Error{classify(err, secured), err}
}

// classify reads croc's errors. croc exports few of them, so most are known by
// their text; engine_test.go checks the common ones against croc itself.
func classify(err error, secured bool) Reason {
	text := strings.ToLower(err.Error())
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(text, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("refused sas verification", "sas verification refused"):
		return ReasonNotVerified
	case has("requires sas support"):
		return ReasonNoVerify
	case has("refusing files", "refused files", context.Canceled.Error()):
		// croc cancels itself when the other side does; wrap has already
		// handled this side's own cancelling.
		return ReasonDeclined
	case isNoLocalSender(err):
		return ReasonNotReady
	case has("could not authenticate a sender", "local discovery failed"):
		// A sender with another code hangs up; with no sender, croc gives up.
		if errors.Is(err, io.EOF) {
			return ReasonWrongCode
		}
		return ReasonNotReady
	case has("room full", "relay admission rejected"):
		return ReasonCodeInUse
	case has("bad password"):
		return ReasonPassword
	case has("password mismatch", "could not secure channel", "pake not successful", "message authentication failed"):
		return ReasonWrongCode
	case errors.Is(err, croc.ErrRelayConnection), errors.Is(err, tcp.ErrAdmissionLimited),
		has("no public relay available", "could not connect to", "no such host", "connection refused", "rate limited"):
		return ReasonRelay
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed),
		has("disconnected", "broken pipe", "connection reset", "i/o timeout"):
		if !secured {
			return ReasonWrongCode
		}
		return ReasonDisconnected
	}
	return ReasonOther
}

func isNoLocalSender(err error) bool {
	return err != nil && strings.Contains(err.Error(), "found no relay addresses")
}
