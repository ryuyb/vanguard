package app

import (
	"fmt"
	"math"
	"time"
	"vanguard/internal/crypto"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// otpTicker is the signal of seconds left in the current code's period.
// The second changes on a timer the window paces: After runs it on the
// main thread, and it re-arms itself until the row goes, which is what
// its cleanup says. Frames do not drive it, so a window that paints no
// frames still counts down.
func otpTicker(period int) *ui.Signal[int] {
	if period <= 0 {
		period = 30
	}
	tick := ui.NewSignal(secondsLeft(period))
	keep := ui.NewSignal(true)
	ui.OnCleanup(func() { keep.Set(false) })
	var step func()
	step = func() {
		if !keep.Peek() {
			return
		}
		if n := secondsLeft(period); n != tick.Peek() {
			tick.Set(n)
		}
		ui.Current().After(time.Until(nextSecond()), step)
	}
	step()
	return tick
}

// otpDial draws the code's countdown: a small ring that empties as the
// code's time runs out, with the seconds left inside it. The ring turns
// from green to amber to red as its time goes.
func otpDial(tick *ui.Signal[int], period int) {
	if period <= 0 {
		period = 30
	}
	ring := ui.Box().Style(
		s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		otpArc(p, r, tick.Peek(), period)
	})
	ui.Effect(func() { tick.Get(); ring.Repaint() })

	ring.Children(func() {
		ui.Text(func() string { return fmt.Sprint(tick.Get()) }).Style(
			s.FontSize(9.5), s.Font("SF Mono"), s.FontWeight(s.Bold),
			s.TextColor(func() s.Color { return otpColor(tick.Get(), period) }),
		)
	})
}

// nextSecond is when the next second of the wall clock falls, so that the
// dial turns as the code's clock does rather than drifting from it.
func nextSecond() time.Time {
	return time.Now().Truncate(time.Second).Add(time.Second)
}

// otpColor is the ring's color for a code with left seconds left: the
// theme's success, warning or danger as the time runs out.
func otpColor(left, period int) s.Color {
	danger := min(5, max(1, period/6))
	warn := min(10, max(2, period/3))
	switch {
	case left <= danger:
		return cDanger
	case left <= warn:
		return cWarning
	}
	return cSuccess
}

// otpArc draws the countdown ring in r: the full track, and the share of
// the period left as an arc starting at the top and running clockwise, as
// a clock does, in the color the time left asks for.
func otpArc(p *ui.Painter, r ui.Rect, left, period int) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	radius := min(r.W, r.H)/2 - 1.25
	const width = 2

	var track ui.Path
	track.Circle(cx, cy, radius)
	p.StrokePath(&track, width, s.Palette.TextMuted.Alpha(0.25))

	frac := float32(left) / float32(period)
	if frac <= 0 {
		return
	}
	if frac > 1 {
		frac = 1
	}
	const steps = 48
	n := int(math.Ceil(float64(frac) * steps))
	if n < 1 {
		n = 1
	}
	sweep := float64(frac) * 2 * math.Pi
	var arc ui.Path
	for i := 0; i <= n; i++ {
		angle := -math.Pi/2 + sweep*float64(i)/float64(n)
		x := cx + radius*float32(math.Cos(angle))
		y := cy + radius*float32(math.Sin(angle))
		if i == 0 {
			arc.MoveTo(x, y)
		} else {
			arc.LineTo(x, y)
		}
	}
	p.StrokePath(&arc, width, otpColor(left, period))
}

// secondsLeft is how many seconds the current code has left.
func secondsLeft(period int) int {
	return crypto.TOTPSecondsLeft(period, time.Now())
}
