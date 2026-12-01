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
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// measure runs fn and returns the peak live heap above the starting point, sampled every millisecond with an
// aggressive GC so garbage does not count as live memory.
func measure(t *testing.T, fn func()) uint64 {
	t.Helper()
	old := debug.SetGCPercent(5)
	defer debug.SetGCPercent(old)
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak atomic.Uint64
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > base.HeapAlloc && m.HeapAlloc-base.HeapAlloc > peak.Load() {
				peak.Store(m.HeapAlloc - base.HeapAlloc)
			}
			select {
			case <-done:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	fn()
	close(done)
	wg.Wait()
	return peak.Load()
}

// Worst case the budget still admits: a 16-bit RGBA PNG at the pixel limit (8 B/px decoded).
func TestWorstAllowedImageStaysWithinMemoryBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates a 16 MP image")
	}
	const w, h = 4000, 4000
	src := image.NewNRGBA64(image.Rect(0, 0, w, h))
	for i := 0; i < len(src.Pix); i += 8 {
		src.Pix[i] = byte(i)
		src.Pix[i+2] = byte(i >> 8)
		src.Pix[i+6], src.Pix[i+7] = 0xFF, 0xFF
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	src = nil
	data := b.Bytes()
	need, _, _, err := Estimate(data)
	if err != nil || need > DecodeBudget {
		t.Fatal("the worst allowed image must fit the budget", need, err)
	}
	var res Result
	peak := measure(t, func() {
		res, err = Process(context.Background(), data, []Spec{{"full", 2048}, {"thumb", 320}, {"small", 64}})
	})
	if err != nil || res.Variants[0].Width != 2048 {
		t.Fatal(err)
	}
	t.Logf("16 MP 16-bit PNG: estimate %d MB, measured peak %d MB", need>>20, peak>>20)
	if peak > DecodeBudget {
		t.Fatalf("peak heap %d MB exceeds the %d MB decode budget", peak>>20, DecodeBudget>>20)
	}
}

func TestBaselineJPEGAtPixelLimitStaysWithinBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates a 16 MP image")
	}
	src := image.NewYCbCr(image.Rect(0, 0, 4000, 4000), image.YCbCrSubsampleRatio444)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, &jpeg.Options{Quality: 50}); err != nil {
		t.Fatal(err)
	}
	src = nil
	data := b.Bytes()
	var err error
	peak := measure(t, func() { _, err = Process(context.Background(), data, []Spec{{"full", 2048}, {"thumb", 320}}) })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("16 MP baseline JPEG: measured peak %d MB", peak>>20)
	if peak > DecodeBudget {
		t.Fatalf("peak heap %d MB exceeds the %d MB decode budget", peak>>20, DecodeBudget>>20)
	}
}

// sofPatched returns a small baseline JPEG whose frame header claims w x h and, when progressive, SOF2.
func sofPatched(t *testing.T, w, h uint16, progressive bool) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewYCbCr(image.Rect(0, 0, 8, 8), image.YCbCrSubsampleRatio420), nil); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	i := bytes.Index(data, []byte{0xFF, 0xC0})
	if i < 0 {
		t.Fatal("no SOF0")
	}
	if progressive {
		data[i+1] = 0xC2
	}
	binary.BigEndian.PutUint16(data[i+5:], h)
	binary.BigEndian.PutUint16(data[i+7:], w)
	return data
}

func TestBudgetRefusesExpensiveFormatsBeforeDecoding(t *testing.T) {
	ctx := context.Background()
	// A progressive JPEG keeps coefficients for every component: 16 MP needs about 240 MB, so it is refused even
	// though it is under the pixel limit. The same size as baseline is fine on paper.
	prog := sofPatched(t, 4000, 4000, true)
	if need, _, _, _ := Estimate(prog); need <= DecodeBudget {
		t.Fatal("progressive estimate too low", need)
	}
	if _, err := Process(ctx, prog, []Spec{{"full", 2048}}); !errors.Is(err, ErrTooManyPixels) {
		t.Fatal("progressive 16 MP JPEG must be refused", err)
	}
	if need, _, _, _ := Estimate(sofPatched(t, 4000, 4000, false)); need > DecodeBudget {
		t.Fatal("baseline estimate", need)
	}
	// 10 MP progressive is allowed.
	if need, _, _, _ := Estimate(sofPatched(t, 3200, 3000, true)); need > DecodeBudget {
		t.Fatal("10 MP progressive must fit", need>>20)
	}
	// Over the pixel limit in any format.
	if _, err := Process(ctx, sofPatched(t, 5000, 4000, false), []Spec{{"full", 2048}}); !errors.Is(err, ErrTooManyPixels) {
		t.Fatal("20 MP baseline must be refused", err)
	}
	// An interlaced 16-bit PNG counts every pass.
	png16 := encodePNG(t, image.NewNRGBA64(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(png16[16:20], 4000)
	binary.BigEndian.PutUint32(png16[20:24], 4000)
	png16[28] = 1
	binary.BigEndian.PutUint32(png16[29:33], crc32.ChecksumIEEE(png16[12:29]))
	if _, err := Process(ctx, png16, []Spec{{"full", 2048}}); !errors.Is(err, ErrTooManyPixels) {
		t.Fatal("interlaced 16 MP 16-bit PNG must be refused", err)
	}
}

func TestDecodesAreSerialized(t *testing.T) {
	decodeSlot <- struct{}{} // another decode in progress
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := Process(ctx, encodePNG(t, solid(4, 4, color.White)), []Spec{{"full", 2048}})
	<-decodeSlot
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("a second decode must wait for the slot", err)
	}
}

// A real progressive 4:4:4 JPEG of 9.6 MP (made with cjpeg -progressive -sample 1x1), the most expensive JPEG layout
// the budget admits at this size.
func TestProgressiveJPEGStaysWithinBudget(t *testing.T) {
	data, err := os.ReadFile("testdata/progressive_444_3200x3000.jpg")
	if err != nil {
		t.Fatal(err)
	}
	need, _, _, err := Estimate(data)
	if err != nil || need > DecodeBudget {
		t.Fatal("estimate", need, err)
	}
	peak := measure(t, func() { _, err = Process(context.Background(), data, []Spec{{"full", 2048}}) })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("9.6 MP progressive JPEG: estimate %d MB, measured peak %d MB", need>>20, peak>>20)
	if peak > DecodeBudget {
		t.Fatalf("peak %d MB exceeds the %d MB decode budget", peak>>20, DecodeBudget>>20)
	}
}
