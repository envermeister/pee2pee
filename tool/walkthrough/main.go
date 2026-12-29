// Command walkthrough lays the pictures that walkthrough_test.go takes of a
// sender and a receiver side by side, with captions and a mouse pointer.
//
//	walkthrough <pictures> <clicks> <out>
package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	xdraw "golang.org/x/image/draw"
)

const (
	framesPerSecond = 12.5
	width, height   = 896, 744
	paneWidth       = 400
	paneHeight      = 580
	barHeight       = 34
	top             = 100
	radius          = 12
)

var (
	backdrop = color.RGBA{0xff, 0xd2, 0x1f, 0xff}
	ink      = color.RGBA{0x2b, 0x22, 0x00, 0xff}
	bar      = color.RGBA{0xf3, 0xf3, 0xf3, 0xff}
	white    = color.RGBA{0xff, 0xff, 0xff, 0xff}
)

var captions = []struct {
	from float64
	text string
}{
	{0, "Drop your files"},
	{3, "Share the code"},
	{6.9, "The other side accepts"},
	{8.9, "Let it flow"},
	{14.2, "Flush. Done!"},
}

type click struct{ At, X, Y float64 }

type pane struct {
	name, title string
	x           int
	clicks      []click
	drags       bool // brings the files to its first click
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 4 {
		log.Fatal("usage: walkthrough <pictures> <clicks> <out>")
	}
	pictures, clicks, out := os.Args[1], os.Args[2], os.Args[3]
	panes := []*pane{
		{name: "sender", title: "You", x: 32, drags: true},
		{name: "receiver", title: "Your friend", x: 32 + paneWidth + 32},
	}
	for _, p := range panes {
		data, err := os.ReadFile(filepath.Join(clicks, p.name+".json"))
		check(err)
		check(json.Unmarshal(data, &p.clicks))
	}
	const fonts = "/System/Library/Fonts/Supplemental/"
	large, small := face(fonts+"Arial Rounded Bold.ttf", 34), face(fonts+"Arial Bold.ttf", 13)
	for n := 0; ; n++ {
		if _, err := os.Stat(picture(pictures, panes[0].name, n)); err != nil {
			log.Printf("%d pictures", n)
			return
		}
		now := float64(n) / framesPerSecond
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(img, img.Bounds(), image.NewUniform(backdrop), image.Point{}, draw.Src)
		caption(img, large, now)
		for _, p := range panes {
			p.window(img, small, load(picture(pictures, p.name, n)))
		}
		for _, p := range panes {
			p.pointer(img, small, now)
		}
		f, err := os.Create(filepath.Join(out, fmt.Sprintf("%03d.png", n)))
		check(err)
		check((&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img))
		check(f.Close())
	}
}

func picture(dir, name string, n int) string {
	return filepath.Join(dir, fmt.Sprintf("%s-%03d.png", name, n))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func load(path string) image.Image {
	f, err := os.Open(path)
	check(err)
	defer f.Close()
	img, err := png.Decode(f)
	check(err)
	return img
}

func face(path string, size float64) font.Face {
	data, err := os.ReadFile(path)
	check(err)
	f, err := opentype.Parse(data)
	check(err)
	out, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72})
	check(err)
	return out
}

func text(img *image.RGBA, f font.Face, s string, centerX, baseline float64, c color.Color) {
	d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: f}
	d.Dot = fixed.Point26_6{X: fixed.Int26_6(centerX*64) - d.MeasureString(s)/2, Y: fixed.Int26_6(baseline * 64)}
	d.DrawString(s)
}

// caption shows the step, and dots for all of them.
func caption(img *image.RGBA, f font.Face, now float64) {
	step := 0
	for i, c := range captions {
		if now >= c.from {
			step = i
		}
	}
	text(img, f, captions[step].text, width/2, 52, ink)
	for i := range captions {
		c := color.RGBA{0xc4, 0xa0, 0x10, 0xff}
		if i == step {
			c = ink
		}
		disc(img, width/2+float64(i-len(captions)/2)*18, 74, 4, c)
	}
}

func (p *pane) window(img *image.RGBA, f font.Face, content image.Image) {
	win := image.Rect(0, 0, paneWidth, barHeight+paneHeight)
	pixels := image.NewRGBA(win)
	draw.Draw(pixels, win, image.NewUniform(bar), image.Point{}, draw.Src)
	for i, c := range []color.RGBA{{0xff, 0x5f, 0x57, 0xff}, {0xfe, 0xbc, 0x2e, 0xff}, {0x28, 0xc8, 0x40, 0xff}} {
		disc(pixels, 18+float64(i)*20, barHeight/2, 6, c)
	}
	text(pixels, f, p.title, paneWidth/2, barHeight/2+5, color.RGBA{0x55, 0x55, 0x55, 0xff})
	xdraw.CatmullRom.Scale(pixels, image.Rect(0, barHeight, paneWidth, barHeight+paneHeight), content, content.Bounds(), draw.Over, nil)

	at := image.Pt(p.x, top)
	shadow := mask(win.Dx(), win.Dy(), func(r *vector.Rasterizer) { rounded(r, 0, 0, float32(win.Dx()), float32(win.Dy()), radius) })
	for i := range 5 {
		draw.DrawMask(img, win.Add(at).Add(image.Pt(0, 2+i)), image.NewUniform(color.RGBA{0, 0, 0, 0x0c}), image.Point{}, shadow, image.Point{}, draw.Over)
	}
	draw.DrawMask(img, win.Add(at), pixels, image.Point{}, shadow, image.Point{}, draw.Over)
}

// pointer travels to each click in time for it.
func (p *pane) pointer(img *image.RGBA, f font.Face, now float64) {
	const travel = 0.9
	at := click{X: paneWidth * 0.72, Y: paneHeight * 0.8}
	if p.drags {
		at = click{X: 24, Y: paneHeight + 40}
	}
	pressed := false
	for _, c := range p.clicks {
		if now < c.At-travel {
			break
		}
		part := min((now-(c.At-travel))/(travel-0.1), 1)
		part = (1 - math.Cos(part*math.Pi)) / 2
		at = click{X: at.X + (c.X-at.X)*part, Y: at.Y + (c.Y-at.Y)*part}
		pressed = math.Abs(now-c.At) < 0.13
		// Then it gets out of the way.
		if since := now - c.At - 0.3; since > 0 {
			part = (1 - math.Cos(min(since/travel, 1)*math.Pi)) / 2
			at = click{X: at.X + (paneWidth-34-at.X)*part, Y: at.Y + (paneHeight*0.62-at.Y)*part}
		}
	}
	if !p.drags && now < p.clicks[0].At-travel {
		return
	}
	x, y := float32(float64(p.x)+at.X), float32(float64(top+barHeight)+at.Y)
	if p.drags && now < p.clicks[0].At {
		folder(img, x-20, y-26)
		text(img, f, "Holiday photos", float64(x)+6, float64(y)+34, ink)
	} else if pressed {
		disc(img, float64(x), float64(y), 15, color.RGBA{0x60, 0x4c, 0x00, 0x60})
	}
	arrow := []float32{0, 0, 0, 19, 4.4, 15, 7.4, 21.6, 10.6, 20.2, 7.7, 13.8, 13.6, 13.4}
	fill(img, white, func(r *vector.Rasterizer) { polygon(r, x-1.6, y-2.6, 1.22, arrow) })
	fill(img, color.RGBA{0, 0, 0, 0xff}, func(r *vector.Rasterizer) { polygon(r, x, y, 1, arrow) })
}

func folder(img *image.RGBA, x, y float32) {
	fill(img, color.RGBA{0x3f, 0x8f, 0xd6, 0xff}, func(r *vector.Rasterizer) {
		rounded(r, x, y, 24, 14, 4)
		rounded(r, x, y+5, 52, 34, 5)
	})
	fill(img, color.RGBA{0x6c, 0xb4, 0xee, 0xff}, func(r *vector.Rasterizer) { rounded(r, x, y+11, 52, 28, 5) })
}

func disc(img *image.RGBA, x, y, r float64, c color.Color) {
	fill(img, c, func(v *vector.Rasterizer) {
		rounded(v, float32(x-r), float32(y-r), float32(2*r), float32(2*r), float32(r))
	})
}

func mask(w, h int, path func(r *vector.Rasterizer)) *image.Alpha {
	r := vector.NewRasterizer(w, h)
	path(r)
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	r.Draw(m, m.Bounds(), image.Opaque, image.Point{})
	return m
}

func fill(img *image.RGBA, c color.Color, path func(r *vector.Rasterizer)) {
	r := vector.NewRasterizer(img.Rect.Dx(), img.Rect.Dy())
	path(r)
	r.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{})
}

func polygon(r *vector.Rasterizer, x, y, scale float32, points []float32) {
	r.MoveTo(x+points[0]*scale, y+points[1]*scale)
	for i := 2; i < len(points); i += 2 {
		r.LineTo(x+points[i]*scale, y+points[i+1]*scale)
	}
	r.ClosePath()
}

func rounded(r *vector.Rasterizer, x, y, w, h, c float32) {
	const k = 0.5523 // makes a quarter circle of a curve
	d := c * (1 - k)
	r.MoveTo(x+c, y)
	r.LineTo(x+w-c, y)
	r.CubeTo(x+w-d, y, x+w, y+d, x+w, y+c)
	r.LineTo(x+w, y+h-c)
	r.CubeTo(x+w, y+h-d, x+w-d, y+h, x+w-c, y+h)
	r.LineTo(x+c, y+h)
	r.CubeTo(x+d, y+h, x, y+h-d, x, y+h-c)
	r.LineTo(x, y+c)
	r.CubeTo(x, y+d, x+d, y, x+c, y)
	r.ClosePath()
}
