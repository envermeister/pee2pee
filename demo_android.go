//go:build android

package main

import (
	"context"

	"fmt"
	"github.com/envermeister/pee2pee/internal/transfer"
	"os"
	"strings"
	"time"
)

// A temporary soak test, not for release.
func (a *app) demo() {
	base := "/data/data/io.github.envermeister.pee2pee/files/"
	data, err := os.ReadFile(base + "demo.txt")
	if err != nil {
		return
	}
	log, _ := os.OpenFile(base+"demo.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	fmt.Fprintf(log, "%s demo start (%v)\n", time.Now().Format("15:04:05"), err)
	send := a.backend.send
	a.backend.send = func(ctx context.Context, paths []string, text string, cfg transfer.Config, h transfer.Handler) (transfer.Result, error) {
		cfg.Relay = "2.getcroc.com:9009"
		return send(ctx, paths, text, cfg, h)
	}
	var code string
	a.cx.Effect(func() {
		if in := a.invite.Get(); in.Code != "" && in.Code != code {
			code = in.Code
			fmt.Fprintf(log, "%s code %s\n", time.Now().Format("15:04:05"), code)
		}
	})
	again := func() {
		a.items.Set(nil)
		a.add(strings.Fields(string(data)), false)
		a.startSend()
	}
	a.cx.AfterFunc(3*time.Second, again)
	go func() {
		for {
			time.Sleep(2 * time.Second)
			a.cx.Post(func() {
				o := a.outcome.GetUntracked()
				if o == nil || a.running.GetUntracked() {
					return
				}
				fmt.Fprintf(log, "%s end %v %v\n", time.Now().Format("15:04:05"), o.err, len(o.result.Files))
				a.leave()
				a.cx.AfterFunc(time.Second, again)
			})
		}
	}()
}
