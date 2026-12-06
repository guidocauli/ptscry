package vt

// ptscry: tests of the local changes of scrollback.go (see ../PATCHES.md).

import (
	"image/color"
	"strconv"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func textLine(s string, w int) uv.Line {
	l := make(uv.Line, w)
	for i := range l {
		l[i] = uv.EmptyCell
	}
	for i, r := range s {
		l[i] = uv.Cell{Content: string(r), Width: 1}
	}
	return l
}

func lineText(l uv.Line) string {
	s := ""
	for _, c := range l {
		s += c.Content
	}
	return s
}

func TestScrollbackRingOrder(t *testing.T) {
	s := NewScrollback(100)
	for i := range 10_000 {
		s.Push(textLine(strconv.Itoa(i), 10))
		if want := min(i+1, 100); s.Len() != want {
			t.Fatalf("after %d pushes Len = %d, want %d", i+1, s.Len(), want)
		}
		if got := lineText(s.Line(s.Len() - 1)); got != strconv.Itoa(i) {
			t.Fatalf("newest = %q, want %d", got, i)
		}
		if got, want := lineText(s.Line(0)), strconv.Itoa(max(0, i-99)); got != want {
			t.Fatalf("oldest = %q, want %s", got, want)
		}
		if len(s.Lines()) != s.Len() {
			t.Fatalf("Lines has %d, Len %d", len(s.Lines()), s.Len())
		}
	}
	if cap(s.buf) > 4*100 {
		t.Fatalf("the buffer grew to %d for 100 lines", cap(s.buf))
	}
	// shrink, then grow again
	s.SetMaxLines(10)
	if s.Len() != 10 || lineText(s.Line(0)) != "9990" || lineText(s.Line(9)) != "9999" {
		t.Fatalf("after SetMaxLines(10): len %d, %q..%q", s.Len(), lineText(s.Line(0)), lineText(s.Line(9)))
	}
	s.SetMaxLines(1000)
	s.Push(textLine("x", 10))
	if s.Len() != 11 || lineText(s.Line(10)) != "x" || lineText(s.Line(0)) != "9990" {
		t.Fatalf("after growing: len %d, %q..%q", s.Len(), lineText(s.Line(0)), lineText(s.Line(10)))
	}
	s.Clear()
	if s.Len() != 0 || len(s.Lines()) != 0 {
		t.Fatalf("after Clear: %d", s.Len())
	}
	s.Push(textLine("y", 10))
	if s.Len() != 1 || lineText(s.Line(0)) != "y" {
		t.Fatalf("after Clear and Push: %d %q", s.Len(), lineText(s.Line(0)))
	}
}

func TestScrollbackTrimsBlankCells(t *testing.T) {
	s := NewScrollback(10)
	l := textLine("ab", 20)
	l[5] = uv.Cell{} // a zero cell in the middle stays (it is before the last non-empty one)
	l[7] = uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: color.RGBA{R: 1, A: 255}}} // a coloured space counts
	s.Push(l)
	if got := len(s.Line(0)); got != 8 {
		t.Fatalf("trimmed to %d cells, want 8", got)
	}
	s.Push(textLine("", 20))
	if got := len(s.Line(1)); got != 0 {
		t.Fatalf("blank line kept %d cells", got)
	}
	l = textLine("a", 20)
	l[3] = uv.Cell{Content: " ", Width: 1, Link: uv.Link{URL: "http://x"}} // a space with a link counts
	s.Push(l)
	if got := len(s.Line(2)); got != 4 {
		t.Fatalf("linked space: %d cells, want 4", got)
	}
}
