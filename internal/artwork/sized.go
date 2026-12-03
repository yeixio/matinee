package artwork

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Widths are the sizes a picture is made in when a player asks for one
// (?w=), so a few copies of each serve every screen. A player asking for
// another width gets the next one up.
var Widths = []int{120, 160, 240, 320, 480, 640, 800, 960, 1280, 1920, 2560, 3840}

// Width is the width a request asks for (?w=), on the Widths ladder, or 0
// for the picture as it is.
func Width(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("w"))
	if err != nil || n <= 0 {
		return 0
	}
	for _, w := range Widths {
		if n <= w {
			return w
		}
	}
	return Widths[len(Widths)-1]
}

// tmdbWidths are TMDB's sizes by width, smallest first.
var tmdbWidths = []struct {
	name  string
	width int
}{{"w92", 92}, {"w154", 154}, {"w185", 185}, {"w300", 300}, {"w342", 342}, {"w500", 500}, {"w780", 780}, {"w1280", 1280}}

// TMDBWidth is src, a TMDB picture, at the smallest of TMDB's sizes at
// least width wide, so the server downloads no more than it needs. Other
// sources are as they are.
func TMDBWidth(src string, width int) string {
	if !tmdbAny.MatchString(src) {
		return src
	}
	size := "original"
	for _, s := range tmdbWidths {
		if s.width >= width {
			size = s.name
			break
		}
	}
	return tmdbAny.ReplaceAllString(src, "${1}"+size+"/")
}

var tmdbAny = regexp.MustCompile(`^(https://image\.tmdb\.org/t/p/)(?:w\d+|h\d+|original)/`)

// resizing limits how many pictures are made smaller at once: each holds a
// whole decoded picture in memory.
var resizing = make(chan struct{}, max(1, runtime.NumCPU()/2))

// sized is the cache file for the picture at path made width wide, or path
// itself when it's no wider than that or can't be read as a picture.
func (c *Cache) sized(path string, width int) string {
	info, err := os.Stat(path)
	if err != nil {
		return path
	}
	key := fmt.Sprintf("sized:%d:%d:%d:%s", width, info.ModTime().UnixNano(), info.Size(), path)
	c.mu.Lock()
	same := c.asIs[key]
	c.mu.Unlock()
	if same {
		return path
	}
	// Pictures that may have see-through parts stay PNG.
	ext := ".jpg"
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".gif", ".webp":
		ext = ".png"
	}
	out, err := c.cached(key, ext, func(dst string) error { return resize(path, width, ext, dst) })
	if errors.Is(err, errAsIs) {
		c.mu.Lock()
		if c.asIs == nil {
			c.asIs = map[string]bool{}
		}
		c.asIs[key] = true
		c.mu.Unlock()
	}
	if err != nil {
		return path
	}
	return out
}

// errAsIs says a picture is served as it is: it's small enough already, or
// isn't one Go reads.
var errAsIs = errors.New("served as it is")

// resize writes the picture at src, width wide, to dst as ext says.
func resize(src string, width int, ext, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= width*115/100 {
		return errAsIs
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}

	resizing <- struct{}{}
	defer func() { <-resizing }()
	img, _, err := image.Decode(f)
	if err != nil {
		return errAsIs
	}
	b := img.Bounds()
	small := image.NewRGBA(image.Rect(0, 0, width, max(1, b.Dy()*width/b.Dx())))
	xdraw.CatmullRom.Scale(small, small.Bounds(), img, b, draw.Src, nil)

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if ext == ".png" {
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(out, small)
	} else {
		err = jpeg.Encode(out, flatten(small), &jpeg.Options{Quality: 85})
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// opaque says whether img has no see-through pixels.
func opaque(img *image.RGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xff {
			return false
		}
	}
	return true
}

// flatten puts img on black, for JPEG.
func flatten(img *image.RGBA) image.Image {
	if opaque(img) {
		return img
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Over)
	return out
}
