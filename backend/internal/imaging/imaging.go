// Package imaging validates uploaded pictures and re-encodes them: profile
// pictures and own wallpapers never reach the disk in the form they were sent.
// Only JPEG, PNG, GIF (first frame) and WebP are accepted; the pixel count is
// checked from the header before anything is decoded, so a small file that
// claims a huge canvas ("decompression bomb") is rejected early.
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"

	// decoders registered with image.Decode
	_ "image/gif"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var (
	ErrTooLarge   = errors.New("Bild ist zu groß")
	ErrNotImage   = errors.New("Kein unterstütztes Bild (JPEG, PNG, GIF oder WebP)")
	ErrTooSmall   = errors.New("Bild ist zu klein")
	ErrDimensions = errors.New("Bildmaße zu groß (höchstens 12000 × 12000 Pixel, 50 Megapixel)")
)

const (
	maxSide   = 12000
	maxPixels = 50_000_000
)

type Options struct {
	MaxBytes int64 // upload limit for the raw file
	MaxW     int   // output bounds; the picture is scaled down to fit
	MaxH     int
	Square   bool // centre-crop to a square first (profile pictures)
	MinSide  int  // reject pictures smaller than this on their short side
	Quality  int  // JPEG quality, default 85
	PNG      bool // encode as PNG and keep transparency (app icons)
}

// Process reads one picture from r and returns it re-encoded as JPEG (or PNG with Options.PNG).
func Process(r io.Reader, o Options) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, o.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > o.MaxBytes {
		return nil, fmt.Errorf("%w (höchstens %d MB)", ErrTooLarge, o.MaxBytes>>20)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrNotImage
	}
	switch format {
	case "jpeg", "png", "gif", "webp":
	default:
		return nil, ErrNotImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrDimensions
	}
	if o.MinSide > 0 && min(cfg.Width, cfg.Height) < o.MinSide {
		return nil, fmt.Errorf("%w (mindestens %d Pixel)", ErrTooSmall, o.MinSide)
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrNotImage
	}
	b := src.Bounds()
	if o.Square {
		side := min(b.Dx(), b.Dy())
		x0 := b.Min.X + (b.Dx()-side)/2
		y0 := b.Min.Y + (b.Dy()-side)/2
		b = image.Rect(x0, y0, x0+side, y0+side)
	}
	w, h := fit(b.Dx(), b.Dy(), o.MaxW, o.MaxH)
	var out bytes.Buffer
	if o.PNG {
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
		if err := png.Encode(&out, dst); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// transparent areas become a dark neutral instead of JPEG black
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.RGBA{0x1a, 0x1c, 0x24, 0xff}}, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	q := o.Quality
	if q <= 0 {
		q = 85
	}
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// fit scales (w,h) down to fit into (maxW,maxH), keeping the aspect ratio. Never scales up.
func fit(w, h, maxW, maxH int) (int, int) {
	if maxW <= 0 || maxH <= 0 || (w <= maxW && h <= maxH) {
		return w, h
	}
	s := min(float64(maxW)/float64(w), float64(maxH)/float64(h))
	return max(1, int(float64(w)*s+0.5)), max(1, int(float64(h)*s+0.5))
}
