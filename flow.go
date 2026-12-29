package main

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// scene is what a flow shows.
type scene int

const (
	sceneHolding   scene = iota // a full page that has to go, while it waits
	sceneSending                // the page lets go into the toilet
	sceneReceiving              // the page fills up from the sender's
)

// The drawings' own size in points, before Width scales them.
var sceneSizes = map[scene]core.Size{
	sceneHolding:   {Width: 110, Height: 130},
	sceneSending:   {Width: 300, Height: 230},
	sceneReceiving: {Width: 212, Height: 230},
}

const (
	flushTime = 900 * time.Millisecond
	// stallTime is how long nothing arrives before the stream turns to drops.
	stallTime = 1.2
)

// flow draws a transfer as what the app is named after.
type flow struct {
	scene scene
	width core.Points
	// done is how much has flowed, from 0 to 1; nil is 0.
	done func() float64
	// over says that the transfer has ended, so that nothing flows anymore.
	over bool
	// flushing empties the toilet.
	flushing func() bool
	label    func() string
	testID   string
}

func (f flow) Render(cx *core.Scope) core.Node {
	size := sceneSizes[f.scene]
	now := core.NewSignal(cx, 0.0) // seconds since the drawing showed
	done := func() float64 {
		if f.done == nil {
			return 0
		}
		return min(max(f.done(), 0), 1)
	}
	flushing := func() bool { return f.flushing != nil && f.flushing() }

	// level follows done smoothly, as croc's progress comes in steps.
	level := done()
	last, lastMoved := level, 0.0
	cx.Effect(func() {
		if cx.Env().ReduceMotion() {
			return
		}
		cx.SetPreferredFrameRate(core.FrameRateRange{Preferred: 30})
		cx.Cleanup(func() { cx.SetPreferredFrameRate(core.FrameRateRange{}) })
		var previous time.Time
		var frame func(at time.Time)
		frame = func(at time.Time) {
			step := 0.0
			if !previous.IsZero() {
				step = min(at.Sub(previous).Seconds(), 0.1)
			}
			previous = at
			t := now.GetUntracked() + step
			if d := core.Untracked(cx, done); d != last {
				last, lastMoved = d, t
			}
			if flushing() {
				level = max(level-step/flushTime.Seconds(), 0)
			} else {
				level += (last - level) * (1 - math.Exp(-6*step))
			}
			now.Set(t)
			cx.RequestAnimationFrame(frame)
		}
		cx.RequestAnimationFrame(frame)
	})

	return core.Canvas{TestID: f.testID, LabelFunc: f.label,
		Style: core.Style{Width: core.Pt(f.width), Height: core.Pt(f.width * size.Height / size.Width), FlexShrink: core.NoShrink},
		Draw: func(d *core.Drawing, box core.Size) {
			t, shown, stalled := now.Get(), level, false
			if cx.Env().ReduceMotion() {
				t, shown = 0, done()
			} else {
				stalled = t-lastMoved > stallTime
			}
			p := &painter{Drawing: d, t: t, pee: cx.ResolveColor(core.ColorAccent), outline: ink}
			if cx.Dark() {
				p.outline = core.RGB(0x8a8a8a)
			}
			scale := float32(box.Width / size.Width)
			d.Scale(scale, scale).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
			switch f.scene {
			case sceneHolding:
				p.holding()
			case sceneSending:
				p.sending(shown, f.over, stalled, flushing())
			case sceneReceiving:
				p.receiving(shown, f.over, stalled)
			}
		}}
}

// Paper is white with dark lines on it in both appearances, as in the logo, so
// that they show on the yellow too.
var ink, paper = core.RGB(0x333333), core.RGB(0xffffff)

// painter draws the scenes at t seconds.
type painter struct {
	*core.Drawing
	t            float64
	pee, outline core.Color
}

func sin(x float64) float32 { return float32(math.Sin(x)) }

// loop is how far a movement that takes period seconds has come, from 0 to 1.
func (p *painter) loop(period, offset float64) float32 {
	_, part := math.Modf(p.t/period + offset)
	return float32(part)
}

func (p *painter) holding() {
	const x, y, w, h = 25, 14, 60, 78
	p.Save().Translate(x+w/2, y+h).Rotate(0.07*sin(p.t*11)).Translate(-(x + w/2), -(y + h))
	// Knees together.
	p.SetStrokeColor(p.outline).SetLineWidth(4).BeginPath()
	p.MoveTo(x+18, y+h).LineTo(x+33, y+h+13).LineTo(x+22, y+h+27).LineTo(x+15, y+h+27)
	p.MoveTo(x+42, y+h).LineTo(x+27, y+h+13).LineTo(x+38, y+h+27).LineTo(x+45, y+h+27)
	p.Stroke()
	p.page(x, y, w, h, 0.88)
	p.face(x+w/2-2, y+36, faceTense)
	p.Restore()
	// Sweat.
	for i := range 2 {
		s := p.loop(1.1, float64(i)*0.5)
		side := float32(1 - 2*i)
		p.drop(x+w/2+side*(w/2+8+6*s), y+18+22*s, 2.6*(1-s))
	}
}

func (p *painter) sending(level float64, over, stalled, flushing bool) {
	const x, y, w, h = 14, 12, 78, 100
	const rim, bottom, left, right = 136, 200, 142, 246
	surface := float32(bottom - level*(bottom-rim-8))
	const landing = 188

	// The bowl is glass, or there would be nothing to see.
	bowl := func() {
		p.BeginPath().MoveTo(left, rim).LineTo(right, rim).
			CubicTo(right, 176, 226, 192, 214, bottom).LineTo(176, bottom).
			CubicTo(160, 192, left+2, 176, left, rim).ClosePath()
	}
	p.SetFillColor(paper).SetStrokeColor(p.outline).SetLineWidth(3.5)
	p.BeginPath().RoundRect(238, 66, 44, 72, 7).Fill().Stroke() // the tank
	p.BeginPath().RoundRect(233, 58, 54, 10, 4).Fill().Stroke()
	handle := float32(0)
	if flushing {
		handle = 0.9
	}
	p.Save().Translate(248, 82).Rotate(handle).BeginPath().MoveTo(0, 0).LineTo(12, 0).SetStrokeColor(ink).Stroke().Restore()
	p.BeginPath().MoveTo(178, bottom).LineTo(212, bottom).LineTo(222, 222).LineTo(168, 222).ClosePath().Fill().Stroke() // the foot
	bowl()
	p.Fill()
	if level > 0.004 {
		p.Save()
		bowl()
		p.Clip()
		waves := float32(1.6)
		if flushing {
			waves = 5
		}
		p.liquid(left, right, surface, bottom, waves)
		p.Restore()
	}
	if !over {
		p.stream(x+w-6, y+h-16, landing, surface, stalled)
	}
	p.SetStrokeColor(p.outline).SetLineWidth(3.5)
	bowl()
	p.Stroke()
	p.SetLineWidth(7).BeginPath().MoveTo(left-6, rim).LineTo(right+4, rim).Stroke()

	held := 0.88 * (1 - level)
	if over {
		held = 0 // flushing empties the bowl, not the page
	}
	p.page(x, y, w, h, held)
	mood := faceRelieved
	if stalled && !over {
		mood = faceTense
	}
	p.face(x+w/2-3, y+44, mood)
}

// receiving has the sender's page, further away, let go into this one.
func (p *painter) receiving(level float64, over, stalled bool) {
	const x, y, w, h = 78, 80, 130, 146
	theirs, ours := faceRelieved, faceHappy
	if stalled && !over {
		theirs = faceTense
	}
	p.page(x, y, w, h, 0.9*level)
	p.face(x+w/2+26, y+74, ours)
	if !over {
		p.stream(46, 40, 138, y+h-float32(0.9*level)*h, stalled)
	}
	p.page(2, 2, 48, 60, 0.88*(1-level))
	p.face(24, 28, theirs)
}

// page is the logo's sheet of paper, with liquid in it up to level.
func (p *painter) page(x, y, w, h float32, level float64) {
	const r = 10
	fold := w * 0.26
	outline := func() {
		p.BeginPath().MoveTo(x+r, y).LineTo(x+w-fold, y).LineTo(x+w, y+fold).
			LineTo(x+w, y+h-r).QuadTo(x+w, y+h, x+w-r, y+h).
			LineTo(x+r, y+h).QuadTo(x, y+h, x, y+h-r).
			LineTo(x, y+r).QuadTo(x, y, x+r, y).ClosePath()
	}
	p.SetFillColor(paper)
	outline()
	p.Fill()
	if level > 0.004 {
		p.Save()
		outline()
		p.Clip()
		p.liquid(x, x+w, y+h-float32(level)*h, y+h, 1.4)
		p.Restore()
	}
	p.SetStrokeColor(p.outline).SetLineWidth(3.5)
	outline()
	p.Stroke()
	p.BeginPath().MoveTo(x+w-fold, y).LineTo(x+w-fold, y+fold).LineTo(x+w, y+fold).Stroke()
}

// liquid fills what is clipped from surface down, with waves and bubbles.
func (p *painter) liquid(left, right, surface, bottom, waves float32) {
	p.SetFillColor(p.pee).BeginPath().MoveTo(left, bottom+4)
	for x := left; x <= right+6; x += 6 {
		p.LineTo(x, surface+waves*sin(float64(x)*0.11+p.t*4)*0.6+waves*sin(float64(x)*0.05-p.t*2.6)*0.4)
	}
	p.LineTo(right+6, bottom+4).ClosePath().Fill()
	p.SetFillColor(core.RGBA(0xffffff, 0.45))
	for i := range 5 {
		s := p.loop(2.4, float64(i)*0.37)
		x := left + (right-left)*(0.2+0.15*float32(i)) + 2*sin(p.t*3+float64(i))
		if y := bottom - (bottom-surface)*s; bottom-surface > 14 && y > surface+5 {
			p.BeginPath().Arc(x, y, 1.2+0.5*float32(i%3), 0, 2*math.Pi, false).Fill()
		}
	}
}

// stream falls from one point to another as thrown water does. A stalled one is
// only a few drops.
func (p *painter) stream(x0, y0, x1, y1 float32, stalled bool) {
	at := func(s float32) (x, y float32) { return x0 + (x1-x0)*s, y0 + (y1-y0)*s*s }
	if stalled {
		for i := range 2 {
			s := p.loop(1.5, float64(i)*0.5)
			x, y := at(s)
			p.drop(x, y, 4)
		}
		return
	}
	path := func() {
		p.BeginPath().MoveTo(x0, y0)
		const steps = 24
		for i := 1; i <= steps; i++ {
			s := float32(i) / steps
			x, y := at(s)
			p.LineTo(x+1.6*s*sin(float64(s)*9-p.t*13), y)
		}
	}
	p.SetStrokeColor(p.pee).SetLineWidth(7)
	path()
	p.Stroke()
	p.Save().SetStrokeColor(core.RGBA(0xffffff, 0.55)).SetLineWidth(2).SetLineDash(9, 15).SetLineDashOffset(float32(-p.t * 190))
	path()
	p.Stroke().Restore()

	for i := range 5 { // the splash
		s := p.loop(0.55, float64(i)*0.21)
		p.drop(x1+float32(i-2)*9*s, y1-26*s+30*s*s, 2.6*(1-0.6*s))
	}
}

func (p *painter) drop(x, y, r float32) {
	if r <= 0.2 {
		return
	}
	p.SetFillColor(p.pee).BeginPath().MoveTo(x, y-2.1*r).
		CubicTo(x+0.5*r, y-1.1*r, x+r, y-0.6*r, x+r, y).
		CubicTo(x+r, y+1.35*r, x-r, y+1.35*r, x-r, y).
		CubicTo(x-r, y-0.6*r, x-0.5*r, y-1.1*r, x, y-2.1*r).ClosePath().Fill()
}

type mood int

const (
	faceTense mood = iota
	faceRelieved
	faceHappy
)

func (p *painter) face(x, y float32, m mood) {
	const apart = 13
	p.SetStrokeColor(ink).SetFillColor(ink).SetLineWidth(3)
	for _, eye := range []float32{x - apart, x + apart} {
		switch m {
		case faceTense: // squeezed shut
			side := float32(1)
			if eye > x {
				side = -1
			}
			p.BeginPath().MoveTo(eye-4*side, y-4).LineTo(eye+3*side, y).LineTo(eye-4*side, y+4).Stroke()
		case faceRelieved:
			p.BeginPath().Arc(eye, y-2, 5, 0.15*math.Pi, 0.85*math.Pi, false).Stroke()
		case faceHappy:
			p.BeginPath().Arc(eye, y, 2.8, 0, 2*math.Pi, false).Fill()
		}
	}
	if m == faceTense {
		p.BeginPath().MoveTo(x-7, y+14)
		for i := 1; i <= 7; i++ {
			p.LineTo(x-7+2*float32(i), y+14+2*float32(1-2*(i%2)))
		}
		p.Stroke()
		return
	}
	p.BeginPath().Arc(x, y+8, 7, 0.1*math.Pi, 0.9*math.Pi, false).Stroke()
}
