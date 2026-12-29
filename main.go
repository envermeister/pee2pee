// Command pee2pee sends files, folders and text straight to another device,
// with croc underneath and each platform's own views on top.
package main

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/envermeister/pee2pee/internal/transfer"
)

func main() {
	nsgo.Run(func(cx *core.Scope) core.Node {
		return newApp(cx, backend{send: transfer.Send, receive: transfer.Receive}).view(cx)
	},
		nsgo.WindowSize(480, 680),
		nsgo.WindowConstraints(core.WindowConstraints{MinWidth: 380, MinHeight: 520}),
	)
}
