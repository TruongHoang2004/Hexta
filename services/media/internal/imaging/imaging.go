// Package imaging decodes images in pure Go and re-encodes resized JPEG variants. Re-encoding drops EXIF and GPS
// metadata; the EXIF orientation is applied to the pixels first so the result displays upright.
package imaging

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // first frame of a GIF
	"image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxPixels blocks decompression bombs: the header is checked before any pixel is decoded.
const MaxPixels = 40_000_000

const jpegQuality = 82

var (
	ErrTooManyPixels = errors.New("image exceeds the pixel limit")
	ErrDecode        = errors.New("image cannot be decoded")
)

// Spec asks for a variant whose longer side is at most Max pixels. Images are never upscaled.
type Spec struct {
	Name string
	Max  int
}

type Encoded struct {
	Name   string
	Data   []byte
	Width  int
	Height int
}

// Result holds the oriented source dimensions and the encoded variants in Spec order.
type Result struct {
	Width    int
	Height   int
	Variants []Encoded
}

// Process decodes data and encodes one JPEG per spec. Specs must be ordered from largest to smallest: each variant
// is scaled from the previous one, which keeps large sources cheap.
func Process(data []byte, specs []Spec) (Result, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return Result{}, ErrDecode
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Result{}, ErrTooManyPixels
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Result{}, ErrDecode
	}
	orientation := Orientation(data)
	var res Result
	current := src
	for i, spec := range specs {
		scaled := fit(current, spec.Max)
		if i == 0 {
			scaled = orient(scaled, orientation)
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return Result{}, ErrDecode
		}
		bounds := scaled.Bounds()
		res.Variants = append(res.Variants, Encoded{Name: spec.Name, Data: buf.Bytes(), Width: bounds.Dx(), Height: bounds.Dy()})
		current = scaled
	}
	res.Width, res.Height = cfg.Width, cfg.Height
	if orientation >= 5 {
		res.Width, res.Height = cfg.Height, cfg.Width
	}
	return res, nil
}

// fit scales img so its longer side is at most max, flattening transparency onto white (JPEG has no alpha).
func fit(img image.Image, max int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if longer := maxInt(w, h); longer > max {
		w = maxInt(1, w*max/longer)
		h = maxInt(1, h*max/longer)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	} else {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	}
	return dst
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
