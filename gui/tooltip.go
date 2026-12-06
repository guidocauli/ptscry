// ptscry-gui - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// tooltip.go: tooltips for any button or indicator. A widget registers its
// text while the pointer is over it (g.tipOn); at the end of the frame the
// text is drawn next to the pointer, after a short delay, inside the window.

package main

import (
	"image"
	"image/color"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const tipDelay = 500 * time.Millisecond

type tipState struct {
	want  string    // text asked in this frame
	cur   string    // text being timed or shown
	since time.Time // when cur started
	ptr   f32.Point // last pointer position (window coordinates)
	tag   byte
}

// tipOn registers the tooltip of a clickable (call it after laying it out).
func (g *gui) tipOn(c *widget.Clickable, text string) {
	if text != "" && c.Hovered() {
		g.tip.want = text
	}
}

// tipped returns w with its tooltip: the widget is laid out, then the text is
// registered if the pointer is over its clickable.
func (g *gui) tipped(c *widget.Clickable, text string, w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		d := w(gtx)
		g.tipOn(c, text)
		return d
	}
}

// smallTip is a small button with its tooltip.
func (g *gui) smallTip(c *widget.Clickable, label, tip string, bg color.NRGBA) layout.Widget {
	return g.tipped(c, tip, g.smallButton(c, label, bg))
}

// tipFrame follows the pointer over the whole window (without taking its
// events) and draws the tooltip asked during the frame; call it last.
func (g *gui) tipFrame(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &g.tip.tag, Kinds: pointer.Move | pointer.Drag | pointer.Enter | pointer.Leave | pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			g.tip.ptr = e.Position
			if e.Kind == pointer.Press || e.Kind == pointer.Leave {
				g.tip.cur, g.tip.want = "", "" // a click or leaving the window hides it
			}
		}
	}
	area := clip.Rect(image.Rectangle{Max: gtx.Constraints.Max}).Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &g.tip.tag)
	pass.Pop()
	area.Pop()

	want := g.tip.want
	g.tip.want = ""
	if want == "" || g.menu.open {
		g.tip.cur = ""
		return
	}
	if want != g.tip.cur {
		g.tip.cur, g.tip.since = want, time.Now()
	}
	if wait := tipDelay - time.Since(g.tip.since); wait > 0 {
		gtx.Execute(op.InvalidateCmd{At: g.tip.since.Add(tipDelay)})
		return
	}
	l := material.Label(g.th, 12, want)
	l.Color = theme.fg
	macro := op.Record(gtx.Ops)
	tg := gtx
	tg.Constraints.Min = image.Point{}
	tg.Constraints.Max.X = min(gtx.Dp(unit.Dp(380)), gtx.Constraints.Max.X-gtx.Dp(8))
	d := layout.Inset{Left: 7, Right: 7, Top: 4, Bottom: 4}.Layout(tg, l.Layout)
	call := macro.Stop()
	W, H := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	x := int(g.tip.ptr.X) + gtx.Dp(12)
	y := int(g.tip.ptr.Y) + gtx.Dp(20)
	if x+d.Size.X > W-gtx.Dp(4) {
		x = max(W-d.Size.X-gtx.Dp(4), 0)
	}
	if y+d.Size.Y > H-gtx.Dp(4) {
		y = max(int(g.tip.ptr.Y)-d.Size.Y-gtx.Dp(8), 0) // above the pointer
	}
	st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	r := image.Rectangle{Max: d.Size}
	paint.FillShape(gtx.Ops, theme.line, clip.UniformRRect(r, gtx.Dp(4)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, theme.input, clip.UniformRRect(r.Inset(1), gtx.Dp(3)).Op(gtx.Ops))
	call.Add(gtx.Ops)
	st.Pop()
}
