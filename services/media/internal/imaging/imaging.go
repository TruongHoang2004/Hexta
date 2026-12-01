// Package imaging decodes images in pure Go and re-encodes resized JPEG variants. Re-encoding drops EXIF and GPS
// metadata; the EXIF orientation is applied to the pixels first so the result displays upright.
//
// Memory is bounded before any pixel is decoded: the header gives the size and pixel format, Estimate turns them
// into the decoder's worst-case peak, and an image over MaxPixels or DecodeBudget is refused. Decodes run one at a
// time in the process (a 16 MP image can need about 150 MB), and scaling never allocates more than one quarter of
// the source per halving step.
package imaging

import (
	"bytes"
	"context"
	"encoding/binary"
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

const (
	// MaxPixels bounds the source size whatever its format.
	MaxPixels = 16_000_000
	// DecodeBudget bounds the estimated peak heap of one decode plus scaling (see Estimate).
	DecodeBudget = 160 << 20
)

const jpegQuality = 82

var (
	ErrTooManyPixels = errors.New("image exceeds the pixel or memory budget")
	ErrDecode        = errors.New("image cannot be decoded")
)

// decodeSlot serializes decodes process-wide, so two large images never decode at once. ffmpeg runs take the same
// slot (see Acquire), so an image decode and a video frame decode never overlap either.
var decodeSlot = make(chan struct{}, 1)

// Acquire takes the process-wide decode slot for other memory-heavy work (ffprobe/ffmpeg). Call release when done;
// do not call Process while holding it.
func Acquire(ctx context.Context) (release func(), err error) {
	select {
	case decodeSlot <- struct{}{}:
		return func() { <-decodeSlot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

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

// Estimate returns the worst-case heap bytes for decoding and scaling data, from its header only.
func Estimate(data []byte) (int64, image.Config, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, cfg, format, ErrDecode
	}
	pixels := int64(cfg.Width) * int64(cfg.Height)
	var perPixel int64
	switch format {
	case "jpeg":
		perPixel = jpegBytesPerPixel(data)
	case "png":
		perPixel = pngBytesPerPixel(cfg.ColorModel, data)
	case "webp":
		perPixel = 8 // lossless keeps an ARGB buffer next to the NRGBA result
	case "gif":
		perPixel = 2
	default:
		return 0, cfg, format, ErrDecode
	}
	// Scaling: the first halving step allocates a quarter of the source as RGBA, later ones less.
	return pixels*perPixel + pixels*4/3, cfg, format, nil
}

// jpegBytesPerPixel: a progressive JPEG keeps int32 coefficients for every component (4 B/px each, full sampling
// assumed) plus the decoded planes; a baseline JPEG only the planes.
func jpegBytesPerPixel(data []byte) int64 {
	progressive, components := jpegFrame(data)
	if components <= 0 {
		components = 4
	}
	if progressive {
		return int64(5 * components)
	}
	return int64(components)
}

func jpegFrame(data []byte) (progressive bool, components int) {
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return true, 0
		}
		marker := data[i+1]
		if marker == 0xFF || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			i++
			continue
		}
		size := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if size < 2 || i+2+size > len(data) {
			return true, 0
		}
		if marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC {
			if size >= 8 {
				components = int(data[i+9])
			}
			return marker == 0xC2 || marker == 0xC6 || marker == 0xCA || marker == 0xCE, components
		}
		i += 2 + size
	}
	return true, 0
}

// pngBytesPerPixel uses the decoded color model; interlaced images also hold each pass.
func pngBytesPerPixel(model color.Model, data []byte) int64 {
	var bpp int64
	switch model {
	case color.RGBA64Model, color.NRGBA64Model:
		bpp = 8
	case color.Gray16Model:
		bpp = 2
	case color.GrayModel:
		bpp = 1
	case color.RGBAModel, color.NRGBAModel:
		bpp = 4
	default: // paletted
		bpp = 1
	}
	if len(data) > 28 && data[28] == 1 { // IHDR interlace method
		bpp *= 2
	}
	return bpp
}

// Process decodes data and encodes one JPEG per spec. Specs must be ordered from largest to smallest: each variant
// is scaled from the previous one.
func Process(ctx context.Context, data []byte, specs []Spec) (Result, error) {
	need, cfg, _, err := Estimate(data)
	if err != nil {
		return Result{}, err
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels || need > DecodeBudget {
		return Result{}, ErrTooManyPixels
	}
	select {
	case decodeSlot <- struct{}{}:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	defer func() { <-decodeSlot }()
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
			src, current = nil, nil // let the decoded source go before encoding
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

// fit scales img so its longer side is at most max, flattening transparency onto white (JPEG has no alpha). Large
// sources are halved first (each step averages 2x2 blocks), so the final bilinear step never skips source pixels and
// no step needs a buffer larger than a quarter of its input.
func fit(img image.Image, max int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	for maxInt(w, h) > 2*max {
		w, h = (w+1)/2, (h+1)/2
		half := image.NewRGBA(image.Rect(0, 0, w, h))
		xdraw.ApproxBiLinear.Scale(half, half.Bounds(), img, b, draw.Src, nil)
		img, b = half, half.Bounds()
	}
	if longer := maxInt(w, h); longer > max {
		w = maxInt(1, w*max/longer)
		h = maxInt(1, h*max/longer)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	} else {
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	}
	return dst
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
