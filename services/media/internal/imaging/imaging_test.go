package imaging

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestProcessResizesWithoutUpscaling(t *testing.T) {
	data := encodePNG(t, solid(3000, 1500, color.RGBA{R: 200, A: 255}))
	res, err := Process(context.Background(), data, []Spec{{"full", 2048}, {"thumb", 320}, {"small", 64}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 3000 || res.Height != 1500 || len(res.Variants) != 3 {
		t.Fatal("source size", res.Width, res.Height, len(res.Variants))
	}
	want := [][2]int{{2048, 1024}, {320, 160}, {64, 32}}
	for i, v := range res.Variants {
		if v.Width != want[i][0] || v.Height != want[i][1] {
			t.Fatal(v.Name, v.Width, v.Height)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(v.Data))
		if err != nil || format != "jpeg" || cfg.Width != v.Width {
			t.Fatal("variant must be a JPEG of the reported size", format, err)
		}
	}
	small, err := Process(context.Background(), encodePNG(t, solid(100, 50, color.White)), []Spec{{"full", 2048}})
	if err != nil || small.Variants[0].Width != 100 || small.Variants[0].Height != 50 {
		t.Fatal("small images are not upscaled", err)
	}
}

func TestProcessFlattensTransparencyOnWhite(t *testing.T) {
	res, err := Process(context.Background(), encodePNG(t, solid(10, 10, color.RGBA{})), []Spec{{"full", 2048}})
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(res.Variants[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(5, 5).RGBA(); r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Fatal("transparent pixels must become white", r>>8, g>>8, b>>8)
	}
}

func TestProcessDecodesWebP(t *testing.T) {
	data, err := os.ReadFile("testdata/red_40x20.webp")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Process(context.Background(), data, []Spec{{"full", 2048}, {"thumb", 10}})
	if err != nil || res.Width != 40 || res.Height != 20 || res.Variants[1].Width != 10 || res.Variants[1].Height != 5 {
		t.Fatal("webp", err, res.Width, res.Height)
	}
}

func TestProcessRejectsPixelBombBeforeDecoding(t *testing.T) {
	// A valid PNG header announcing 10000x5000 (50 MP) with a tiny body: only the header may be read.
	data := encodePNG(t, solid(1, 1, color.Black))
	binary.BigEndian.PutUint32(data[16:20], 10000)
	binary.BigEndian.PutUint32(data[20:24], 5000)
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	if _, err := Process(context.Background(), data, []Spec{{"full", 2048}}); !errors.Is(err, ErrTooManyPixels) {
		t.Fatal("pixel cap", err)
	}
	if _, err := Process(context.Background(), []byte("not an image"), []Spec{{"full", 2048}}); !errors.Is(err, ErrDecode) {
		t.Fatal("garbage", err)
	}
}

// withOrientation inserts an EXIF APP1 segment carrying orientation o after the SOI marker.
func withOrientation(jpegData []byte, o uint16, order binary.ByteOrder) []byte {
	tiff := make([]byte, 8+2+12+4)
	if order == binary.LittleEndian {
		copy(tiff, "II")
	} else {
		copy(tiff, "MM")
	}
	order.PutUint16(tiff[2:], 42)
	order.PutUint32(tiff[4:], 8)
	order.PutUint16(tiff[8:], 1)
	order.PutUint16(tiff[10:], 0x0112)
	order.PutUint16(tiff[12:], 3)
	order.PutUint32(tiff[14:], 1)
	order.PutUint16(tiff[18:], o)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, jpegData[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, jpegData[2:]...)
}

func TestOrientationIsAppliedAndMetadataDropped(t *testing.T) {
	// Left half black, right half white, 40x20; orientation 6 means "rotate 90 clockwise to display".
	img := solid(40, 20, color.White)
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			img.Set(x, y, color.Black)
		}
	}
	data := withOrientation(encodeJPEG(t, img), 6, binary.BigEndian)
	if Orientation(data) != 6 || Orientation(withOrientation(encodeJPEG(t, img), 3, binary.LittleEndian)) != 3 {
		t.Fatal("orientation parse")
	}
	res, err := Process(context.Background(), data, []Spec{{"full", 2048}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 20 || res.Height != 40 || res.Variants[0].Width != 20 || res.Variants[0].Height != 40 {
		t.Fatal("rotated size", res.Width, res.Height)
	}
	out := res.Variants[0].Data
	if bytes.Contains(out, []byte("Exif")) {
		t.Fatal("re-encoded image must not carry EXIF")
	}
	decoded, _ := jpeg.Decode(bytes.NewReader(out))
	// After a clockwise rotation the black (left) half is on top.
	if r, _, _, _ := decoded.At(10, 5).RGBA(); r>>8 > 60 {
		t.Fatal("top must be black after rotation", r>>8)
	}
	if r, _, _, _ := decoded.At(10, 35).RGBA(); r>>8 < 200 {
		t.Fatal("bottom must be white after rotation", r>>8)
	}
}

func TestOrientationIgnoresMalformedSegments(t *testing.T) {
	for _, data := range [][]byte{nil, {0xFF, 0xD8}, {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF}, append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 10}, "Exif\x00\x00MM"...)} {
		if Orientation(data) != 1 {
			t.Fatal("malformed input must default to 1")
		}
	}
	for o := 1; o <= 8; o++ {
		src := solid(4, 2, color.White)
		got := orient(src, o)
		w, h := got.Bounds().Dx(), got.Bounds().Dy()
		if (o >= 5 && (w != 2 || h != 4)) || (o < 5 && (w != 4 || h != 2)) {
			t.Fatal("orient size", o, w, h)
		}
	}
}
