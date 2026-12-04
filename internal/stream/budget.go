package stream

import (
	"time"

	"github.com/yeixio/matinee/internal/hwaccel"
	"github.com/yeixio/matinee/internal/store"
)

// A CPU-only server learns how much it can convert while someone watches.
// An old Mac mini or a Raspberry Pi can't make a 1080p adaptive stream of
// every file ahead of real time, and a player that gets its pieces slower
// than it plays them stalls however good its connection is. So a while
// into each conversion on the CPU, its speed is judged: too slow, and the
// next conversions of files like it (as big, and as HDR) start one step
// lower; with plenty to spare, a step goes back. A player that keeps
// stalling starts its stream again and gets the lower step (web and apps).

// What makes a file heavy to convert on the CPU.
type heaviness struct {
	// big: wider than 1080p (4K), so decoding alone is several times the work.
	big bool
	// toneMapped: HDR made SDR, the slowest filter there is.
	toneMapped bool
	// chip: a video decoder chip decodes, and the CPU only does the rest
	// (hwaccel.DecodeOnly), so it keeps up with more.
	chip bool
}

func heavinessOf(it store.Item, toneMapped bool, mode hwaccel.Mode) heaviness {
	return heaviness{big: it.Width != nil && *it.Width > 1920, toneMapped: toneMapped, chip: mode == hwaccel.DecodeOnly}
}

const (
	// judgeAfter is how long a conversion runs before its speed counts:
	// FFmpeg starts slowly, and the first pieces say little.
	judgeAfter = 45 * time.Second
	// Below slowSpeed times real time a player soon catches up with the
	// conversion; above fastSpeed there's room for a step more.
	slowSpeed     = 1.3
	verySlowSpeed = 0.9
	fastSpeed     = 3.0
	// minCPUTop is as low as the learned limit goes (360p's width).
	minCPUTop = 640
)

// A head start: on a CPU that has been too slow for files like this, or
// for 4K HDR (the heaviest there is), playback starts once this many pieces
// (12 s) are made, waiting at most headStartWait. Past that it starts
// anyway.
const (
	headStartPieces = 3
	headStartWait   = 20 * time.Second
)

// needsHeadStart says whether a CPU conversion of a file of h waits for a
// head start.
func (t *Transcoder) needsHeadStart(h heaviness) bool {
	return (h.big && h.toneMapped) || t.cpuTop(h) != 0
}

// cpuTop is the widest step a CPU conversion of files of h may start
// with; 0 for no limit yet.
func (t *Transcoder) cpuTop(h heaviness) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cpuTops[h]
}

// withinCPUTop leaves out the steps wider than the learned limit for h,
// keeping the smallest one offered if that's all of them.
func (t *Transcoder) withinCPUTop(h heaviness, offered []Step) []Step {
	top := t.cpuTop(h)
	if top == 0 {
		return offered
	}
	var out []Step
	for _, s := range offered {
		if s.Width <= top {
			out = append(out, s)
		}
	}
	if len(out) == 0 && len(offered) > 0 {
		out = offered[len(offered)-1:]
	}
	return out
}

// judgeSpeeds looks at CPU conversions that have run long enough and not
// been judged yet, and moves the limit for files like theirs.
func (t *Transcoder) judgeSpeeds(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cpuTops == nil {
		t.cpuTops = map[heaviness]int{}
	}
	for _, s := range t.sessions {
		if s.judged || !s.mode.SoftwareEncode() || s.copyVideo || s.audioOnly || s.live || s.topWidth == 0 ||
			s.saving || s.paused || isDone(s) || now.Sub(s.started) < judgeAfter {
			continue
		}
		speed := s.speed(now)
		if speed == 0 {
			continue
		}
		s.judged = true
		cur := t.cpuTops[s.heavy]
		switch {
		case speed < slowSpeed:
			next := stepBelow(s.topWidth)
			// Slower than real time: one step down isn't enough.
			if speed < verySlowSpeed && stepBelow(next) >= minCPUTop {
				next = stepBelow(next)
			}
			if next < minCPUTop || (cur != 0 && next >= cur) {
				continue
			}
			t.cpuTops[s.heavy] = next
			t.Log.Info("the CPU can't convert files like this fast enough to keep ahead of the player; the next ones start a step lower",
				"session", s.id, "item", s.itemID, "speed", speed, "width", s.topWidth, "nextWidth", next, "4k", s.heavy.big, "toneMapped", s.heavy.toneMapped)
		case speed > fastSpeed && cur != 0 && s.topWidth >= cur:
			up := stepAbove(cur)
			if up == 0 {
				delete(t.cpuTops, s.heavy)
			} else {
				t.cpuTops[s.heavy] = up
			}
			t.Log.Info("the CPU converts files like this with room to spare; the next ones start a step higher",
				"session", s.id, "item", s.itemID, "speed", speed, "width", s.topWidth, "nextWidth", up)
		}
	}
}

// stepBelow is the width of the step under one width wide, or 0.
func stepBelow(width int) int {
	for _, s := range Steps {
		if s.Width < width {
			return s.Width
		}
	}
	return 0
}

// stepAbove is the width of the step over one width wide, or 0 when
// that's the best there is.
func stepAbove(width int) int {
	up := 0
	for _, s := range Steps {
		if s.Width > width {
			up = s.Width
		}
	}
	if up == Steps[0].Width {
		return 0
	}
	return up
}
