package mediabridge

import (
	"testing"
	"time"
)

func TestOpusSamples(t *testing.T) {
	for _, c := range []struct {
		p    []byte
		want int
	}{
		{[]byte{0xfc}, 960},        // CELT 20 ms
		{[]byte{0xf0}, 480},        // CELT 10 ms
		{[]byte{0xf1}, 960},        // two 10 ms frames
		{[]byte{0xf3, 0x03}, 1440}, // three
		{[]byte{0x00}, 480},        // SILK 10 ms
		{nil, 480},
	} {
		if got := opusSamples(c.p); got != c.want {
			t.Errorf("%x: %d, want %d", c.p, got, c.want)
		}
	}
}

// A console sends no sound while it's quiet: after the gap the sound's
// time jumps to the clock, so it stays with the picture, but packets
// that come in a burst still follow on one after another.
func TestAudioFollowsClockAfterGap(t *testing.T) {
	k := NewPacker()
	at := k.start
	k.now = func() time.Time { return at }
	opus10ms := []byte{0xf0}
	ts := func() uint32 { return k.Audio(opus10ms)[0].Timestamp }

	at = k.start.Add(time.Second)
	if got := ts(); got != 48000 {
		t.Fatalf("first packet at 1 s: %d, want 48000", got)
	}
	// A burst: three packets at once follow on 10 ms each.
	if a, b := ts(), ts(); a != 48480 || b != 48960 {
		t.Fatalf("burst: %d %d, want 48480 48960", a, b)
	}
	// Five quiet seconds, then sound again.
	at = k.start.Add(6 * time.Second)
	if got := ts(); got != 6*48000 {
		t.Fatalf("after the gap: %d, want %d", got, 6*48000)
	}
	// A little late (Wi-Fi jitter) doesn't jump.
	at = at.Add(50 * time.Millisecond)
	if got := ts(); got != 6*48000+480 {
		t.Fatalf("slightly late: %d, want %d", got, 6*48000+480)
	}
}
