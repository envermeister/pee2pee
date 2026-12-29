package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/envermeister/pee2pee/internal/localsend"
	"github.com/envermeister/pee2pee/internal/transfer"
)

// prepare answers a LocalSend offer, at once for a favorite with Quick Save,
// and through the app's normal review screen for everyone else.
func (s *nearbyService) prepare(req *localsend.IncomingRequest) {
	if s.a.running.GetUntracked() {
		req.Decline()
		return
	}
	auto := s.a.settings.GetUntracked().QuickSave && s.favorite(req.Sender.Fingerprint)
	dir := s.a.receiveDir()
	s.a.start(receiving, func(ctx context.Context, h transfer.Handler) (transfer.Result, error) {
		return s.receive(ctx, req, h, auto, dir)
	})
}

func (s *nearbyService) receive(ctx context.Context, req *localsend.IncomingRequest, h transfer.Handler, auto bool, dir string) (transfer.Result, error) {
	if h.Stage != nil {
		h.Stage(transfer.StageConnected)
	}
	offer := transfer.Offer{Total: req.Total, Peer: req.Sender.Alias}
	selected := map[string]bool{}
	for _, f := range req.Files {
		offer.Files = append(offer.Files, transfer.File{Name: f.FileName, Size: f.Size, ID: f.ID})
		selected[f.ID] = true
	}
	offer.Selection = &transfer.OfferSelection{Selected: selected}
	message := ""
	if len(req.Files) == 1 && req.Files[0].Preview != "" && strings.HasPrefix(req.Files[0].FileType, "text/") {
		offer.Text = true
		message = req.Files[0].Preview
	}
	if !auto && (h.Offer == nil || !h.Offer(ctx, offer)) {
		req.Decline()
		return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonDeclined, Err: errors.New("declined")}
	}
	if offer.Selection != nil && offer.Selection.Count() == 0 {
		req.Decline()
		return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonDeclined, Err: errors.New("nothing selected")}
	}
	if !req.Accept(dir, offer.Selection.IDs(offer.Files)) {
		return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonDeclined, Err: errors.New("the offer was already answered")}
	}
	total := req.Total
	if offer.Selection != nil {
		total = 0
		for _, f := range offer.Files {
			if offer.Selection.Selected[f.ID] {
				total += f.Size
			}
		}
	}
	sess := &localSession{req: req, done: make(chan localsend.SessionResult, 1),
		total: total, received: map[string]int64{}, handler: h}
	s.nodeMu.Lock()
	s.sessions[req.SessionID] = sess
	s.nodeMu.Unlock()
	if h.Stage != nil {
		h.Stage(transfer.StageMoving)
	}
	select {
	case result := <-sess.done:
		s.nodeMu.Lock()
		delete(s.sessions, req.SessionID)
		s.nodeMu.Unlock()
		if result.Status != localsend.StatusCompleted {
			return transfer.Result{}, nearbySessionError(result)
		}
		res := transfer.Result{Total: sess.total, Text: message, Path: dir}
		for _, f := range result.Files {
			if f.Status != "done" {
				continue
			}
			res.Files = append(res.Files, transfer.File{Name: f.FileName, Size: f.Size})
			if len(result.Files) == 1 && f.Path != "" {
				res.Path = f.Path
			}
		}
		return res, nil
	case <-ctx.Done():
		if node := s.currentNode(); node != nil {
			node.CancelReceive(req.SessionID)
		}
		s.nodeMu.Lock()
		delete(s.sessions, req.SessionID)
		s.nodeMu.Unlock()
		return transfer.Result{}, &transfer.Error{Reason: transfer.ReasonCancelled, Err: ctx.Err()}
	}
}

func nearbySessionError(result localsend.SessionResult) error {
	reason := transfer.ReasonDisconnected
	if result.Status == localsend.StatusCancelled {
		reason = transfer.ReasonDeclined
	}
	var err error = errors.New("the nearby transfer did not finish")
	for _, f := range result.Files {
		if f.Error != "" {
			err = errors.New(f.Error)
			if strings.Contains(strings.ToLower(f.Error), "checksum") {
				reason = transfer.ReasonChecksum
			}
			break
		}
	}
	return &transfer.Error{Reason: reason, Err: err}
}

func (s *nearbyService) receiveProgress(p localsend.Progress) {
	s.nodeMu.Lock()
	sess := s.sessions[p.SessionID]
	s.nodeMu.Unlock()
	if sess == nil || sess.handler.Progress == nil {
		return
	}
	sess.received[p.FileID] = p.Received
	var done int64
	for _, n := range sess.received {
		done += n
	}
	now := time.Now()
	speed := float64(0)
	if !sess.lastAt.IsZero() && now.Sub(sess.lastAt) > 0 {
		speed = float64(done-sess.lastDone) / now.Sub(sess.lastAt).Seconds()
	}
	sess.lastAt, sess.lastDone = now, done
	sess.handler.Progress(transfer.Progress{File: p.FileName, Done: done, Total: sess.total, Speed: speed})
}

func (s *nearbyService) receiveDone(result localsend.SessionResult) {
	s.nodeMu.Lock()
	sess := s.sessions[result.SessionID]
	s.nodeMu.Unlock()
	if sess != nil {
		sess.done <- result
	}
}
