package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func pngOf(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 200, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestProcessSquareCropAndReencode(t *testing.T) {
	out, err := Process(bytes.NewReader(pngOf(640, 400)), Options{MaxBytes: 5 << 20, MaxW: 256, MaxH: 256, Square: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "jpeg" {
		t.Fatalf("output is not JPEG: %v %s", err, format)
	}
	if cfg.Width != 256 || cfg.Height != 256 {
		t.Errorf("size %dx%d, want 256x256", cfg.Width, cfg.Height)
	}
}

func TestProcessKeepsAspectAndNeverUpscales(t *testing.T) {
	out, err := Process(bytes.NewReader(pngOf(3000, 1000)), Options{MaxBytes: 50 << 20, MaxW: 1500, MaxH: 1500})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := jpeg.DecodeConfig(bytes.NewReader(out))
	if cfg.Width != 1500 || cfg.Height != 500 {
		t.Errorf("size %dx%d, want 1500x500", cfg.Width, cfg.Height)
	}
	out, _ = Process(bytes.NewReader(pngOf(300, 200)), Options{MaxBytes: 5 << 20, MaxW: 2560, MaxH: 1600})
	cfg, _ = jpeg.DecodeConfig(bytes.NewReader(out))
	if cfg.Width != 300 || cfg.Height != 200 {
		t.Errorf("upscaled to %dx%d", cfg.Width, cfg.Height)
	}
}

func TestProcessRejects(t *testing.T) {
	big := pngOf(100, 100)
	if _, err := Process(bytes.NewReader(big), Options{MaxBytes: int64(len(big) - 1), MaxW: 10, MaxH: 10}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("size limit: %v", err)
	}
	if _, err := Process(strings.NewReader("<svg xmlns='http://www.w3.org/2000/svg'/>"), Options{MaxBytes: 1 << 20}); !errors.Is(err, ErrNotImage) {
		t.Errorf("svg accepted: %v", err)
	}
	if _, err := Process(strings.NewReader("GIF89a garbage"), Options{MaxBytes: 1 << 20}); err == nil {
		t.Errorf("garbage accepted: %v", err)
	}
	if _, err := Process(bytes.NewReader(pngOf(20, 20)), Options{MaxBytes: 1 << 20, MinSide: 32}); !errors.Is(err, ErrTooSmall) {
		t.Errorf("tiny image accepted: %v", err)
	}
}

// A PNG header that claims 60000×60000 pixels must be rejected before decoding.
func TestProcessRejectsDecompressionBomb(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 60000)
	binary.BigEndian.PutUint32(ihdr[4:], 60000)
	ihdr[8], ihdr[9] = 8, 2 // 8 bit RGB
	chunk := append([]byte("IHDR"), ihdr...)
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	if _, err := Process(&b, Options{MaxBytes: 1 << 20}); !errors.Is(err, ErrDimensions) {
		t.Errorf("bomb not rejected: %v", err)
	}
}
