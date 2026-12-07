package api

import "testing"

func TestPastCutOff(t *testing.T) {
	const cut = 2256_500 // 37:36.5
	for _, c := range []struct {
		start float64
		want  bool
	}{{0, false}, {2000, false}, {2251, false}, {2252, true}, {2300, true}} {
		if got := pastCutOff(cut, c.start); got != c.want {
			t.Errorf("start %v: %v, want %v", c.start, got, c.want)
		}
	}
	if pastCutOff(0, 5000) {
		t.Error("a whole file counted as cut off")
	}
	if got := clockTime(cut); got != "37:36" {
		t.Errorf("clockTime = %q, want 37:36", got)
	}
	if got := clockTime(6264_157); got != "1:44:24" {
		t.Errorf("clockTime = %q, want 1:44:24", got)
	}
}
