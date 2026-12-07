package probe

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
)

// cutOffSteps is how many jumps CutOff takes to find where a cut-off file's
// data ends: each halves the stretch it's in, so 10 find it within about
// a thousandth of the film (6 s of a 100-minute one).
const cutOffSteps = 10

// cutOff finds where a video's data ends when that's well before the end
// its header gives, as in a download whose end was never written: the
// header and index say the film runs 1:44:24, but the file stops at 37:36.
// It returns that point in milliseconds, or 0 for a file that's whole (or
// when it can't tell, say because the share is slow). It reads only a few
// packets at a time, jumping in from the index, so a whole file costs one
// small read near its end.
func (p Prober) cutOff(ctx context.Context, file string, mi MediaInfo) (int64, error) {
	if len(mi.Video) == 0 || mi.DurationMs < 2*60*1000 || mi.Size <= 0 {
		return 0, nil
	}
	end := float64(mi.DurationMs) / 1000 * 0.95
	ok, last, err := p.readsAt(ctx, file, end, mi.Size)
	if err != nil || ok {
		return 0, err
	}
	// Somewhere between the start and near the end, the data stops.
	lo, hi := 0.0, end
	if ok, pts, err := p.readsAt(ctx, file, 0, mi.Size); err != nil || !ok {
		return 0, err // not even the start: ffprobe's error says enough
	} else {
		last = max(last, pts)
	}
	for range cutOffSteps {
		mid := (lo + hi) / 2
		ok, pts, err := p.readsAt(ctx, file, mid, mi.Size)
		if err != nil {
			return 0, err
		}
		// A jump past the end of the data can still land on the last
		// packets there is (Matroska does), which says where it ends.
		last = max(last, pts)
		if ok {
			lo = mid
		} else {
			hi = mid
		}
	}
	return int64(last * 1000), nil
}

// readsAt jumps to at seconds into file and reads a few video packets,
// reporting whether it found any there (from the keyframe before at on)
// within the file's size, and the latest such packet's time. A file cut off
// before at has none there: ffprobe finds no packets, only ones its index
// places past the end of the file (MP4), or the last ones before the end
// of its data, well before at (Matroska).
func (p Prober) readsAt(ctx context.Context, file string, at float64, size int64) (bool, float64, error) {
	out, err := p.run(ctx, file, "-select_streams", "v:0", "-read_intervals", strconv.FormatFloat(at, 'f', 3, 64)+"%+#5",
		"-show_entries", "packet=pts_time,pos,size")
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			return false, 0, err // slow, not cut off: no verdict
		}
		return false, 0, nil
	}
	return packetsWithin(out, size, at-keyframeGap)
}

// keyframeGap is how far before the point asked for a jump may land: on
// the keyframe before it. Films have one every few seconds.
const keyframeGap = 30.0

// packetsWithin reads ffprobe's packet list, reporting whether any packet
// within size bytes is from 'from' seconds on, and the latest such packet's
// time.
func packetsWithin(out []byte, size int64, from float64) (bool, float64, error) {
	var o struct {
		Packets []struct {
			PTS  string `json:"pts_time"`
			Pos  string `json:"pos"`
			Size string `json:"size"`
		} `json:"packets"`
	}
	if err := json.Unmarshal(out, &o); err != nil {
		return false, 0, nil
	}
	ok, last := false, 0.0
	for _, pk := range o.Packets {
		pos, err1 := strconv.ParseInt(pk.Pos, 10, 64)
		n, err2 := strconv.ParseInt(pk.Size, 10, 64)
		if err1 != nil || err2 != nil || pos+n > size {
			continue
		}
		if t, err := strconv.ParseFloat(pk.PTS, 64); err == nil {
			last = max(last, t)
			ok = ok || t >= from
		}
	}
	return ok, last, nil
}
