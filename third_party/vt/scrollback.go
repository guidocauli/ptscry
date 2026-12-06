package vt

import (
	"slices"

	uv "github.com/charmbracelet/ultraviolet"
)

// DefaultScrollbackSize is the default maximum number of lines in the scrollback buffer.
const DefaultScrollbackSize = 10000

// Scrollback represents a scrollback buffer that stores lines scrolled off the screen.
//
// ptscry: the lines live in buf[start:]. Dropping the oldest line advances
// start instead of shifting the whole slice (slices.Delete(lines, 0, 1) moved
// every line at every new line once the buffer was full: with 10 000 lines an
// output of a few MB took seconds, with 1 000 000 it stalled). The dead head
// is reclaimed in one copy once it is as long as the buffer: O(1) amortized.
type Scrollback struct {
	buf      []uv.Line
	start    int
	lines    []uv.Line // buf[start:], kept in step (Lines returns it)
	maxLines int
}

// compact drops the dead head when it is as long as the live part.
func (s *Scrollback) compact() {
	if s.start > 0 && s.start >= len(s.buf)-s.start {
		n := copy(s.buf, s.buf[s.start:])
		clear(s.buf[n:])
		s.buf = s.buf[:n]
		s.start = 0
	}
	s.lines = s.buf[s.start:]
}

// NewScrollback creates a new scrollback buffer with the given maximum number of lines.
func NewScrollback(maxLines int) *Scrollback {
	if maxLines <= 0 {
		maxLines = DefaultScrollbackSize
	}
	s := &Scrollback{
		buf:      make([]uv.Line, 0, min(maxLines, 1000)), // Pre-allocate reasonable capacity
		maxLines: maxLines,
	}
	s.lines = s.buf[:0]
	return s
}

// Push adds a line to the scrollback buffer.
// If the buffer is full, the oldest line is removed.
func (s *Scrollback) Push(line uv.Line) {
	if s == nil || s.maxLines <= 0 {
		return
	}

	// Find last non-empty cell to trim trailing empty cells.
	// This helps with wrapping and window resizing.
	lastNonEmpty := -1
	for i := len(line) - 1; i >= 0; i-- {
		c := &line[i]
		if blankCell(c) {
			continue // ptscry: fast path, no Equal (it was half of the time of Push)
		}
		if !c.IsZero() && !c.Equal(&uv.EmptyCell) {
			lastNonEmpty = i
			break
		}
	}

	// Clone the line content up to and including the last non-empty cell
	cloned := slices.Clone(line[:lastNonEmpty+1])

	for len(s.buf)-s.start >= s.maxLines {
		// Remove the oldest line (see Scrollback)
		s.buf[s.start] = nil
		s.start++
	}
	s.buf = append(s.buf, cloned)
	s.compact()
}

// blankCell: c is the zero cell or uv.EmptyCell without style nor link (the
// common case), decided without comparing colors.
func blankCell(c *uv.Cell) bool {
	return (c.Content == " " || c.Content == "") && c.Width <= 1 &&
		c.Style.Fg == nil && c.Style.Bg == nil && c.Style.UnderlineColor == nil &&
		c.Style.Underline == 0 && c.Style.Attrs == 0 &&
		c.Link.URL == "" && c.Link.Params == "" &&
		(c.Content == "") == (c.Width == 0)
}

// PushN adds n lines from the buffer starting at line y to the scrollback.
func (s *Scrollback) PushN(buf *uv.RenderBuffer, y, n int) {
	if s == nil || buf == nil || n <= 0 {
		return
	}

	for i := range min(n, buf.Height()-y) {
		if line := buf.Line(y + i); line != nil {
			s.Push(line)
		}
	}
}

// Len returns the number of lines in the scrollback buffer.
func (s *Scrollback) Len() int {
	if s == nil {
		return 0
	}
	return len(s.lines)
}

// MaxLines returns the maximum number of lines the scrollback buffer can hold.
func (s *Scrollback) MaxLines() int {
	if s == nil {
		return 0
	}
	return s.maxLines
}

// SetMaxLines sets the maximum number of lines in the scrollback buffer.
// If the current number of lines exceeds the new maximum, oldest lines are removed.
func (s *Scrollback) SetMaxLines(maxLines int) {
	if s == nil || maxLines <= 0 {
		return
	}

	s.maxLines = maxLines
	if n := len(s.buf) - s.start; n > maxLines {
		// Remove oldest lines
		clear(s.buf[s.start : s.start+n-maxLines])
		s.start += n - maxLines
	}
	s.compact()
}

// Line returns the line at the given index.
// Index 0 is the oldest line, Len()-1 is the most recent.
// Returns nil if index is out of bounds.
func (s *Scrollback) Line(index int) uv.Line {
	if s == nil || index < 0 || index >= len(s.lines) {
		return nil
	}
	return s.lines[index]
}

// Lines returns all lines in the scrollback buffer.
// Index 0 is the oldest line.
func (s *Scrollback) Lines() []uv.Line {
	if s == nil {
		return nil
	}
	return s.lines
}

// Clear removes all lines from the scrollback buffer.
func (s *Scrollback) Clear() {
	if s == nil {
		return
	}
	clear(s.buf)
	s.buf, s.start = s.buf[:0], 0
	s.lines = s.buf[:0]
}

// CellAt returns the cell at the given position in the scrollback buffer.
// x is the column, y is the line index (0 = oldest).
// Returns nil if position is out of bounds.
func (s *Scrollback) CellAt(x, y int) *uv.Cell {
	line := s.Line(y)
	if line == nil || x < 0 || x >= len(line) {
		return nil
	}
	return &line[x]
}
