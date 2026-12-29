package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// halves returns a w x h image: left half red, right half blue.
func halves(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{255, 0, 0, 255}
			if x >= w/2 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

func encodeJPEGTest(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withExif inserts an APP1 segment with an orientation tag and a fake GPS
// marker string right after the JPEG's SOI marker.
func withExif(jpg []byte, orientation uint16) []byte {
	tiff := []byte("II*\x00\x08\x00\x00\x00") // little endian, IFD0 at offset 8
	ifd := make([]byte, 2+12+4)
	binary.LittleEndian.PutUint16(ifd[0:], 1)      // one entry
	binary.LittleEndian.PutUint16(ifd[2:], 0x0112) // Orientation
	binary.LittleEndian.PutUint16(ifd[4:], 3)      // SHORT
	binary.LittleEndian.PutUint32(ifd[6:], 1)      // count
	binary.LittleEndian.PutUint16(ifd[10:], orientation)
	payload := append([]byte("Exif\x00\x00"), append(tiff, ifd...)...)
	payload = append(payload, []byte("GPS 17.7142N 83.3237E")...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	seg = append(seg, payload...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func isRed(c color.Color) bool { r, g, b, _ := c.RGBA(); return r > 0xC000 && g < 0x4000 && b < 0x4000 }
func isBlue(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return b > 0xC000 && r < 0x4000 && g < 0x4000
}

func TestProcessAvatarSizesAndStripsMetadata(t *testing.T) {
	src := withExif(encodeJPEGTest(t, halves(800, 600)), 1)
	if exifOrientation(src) != 1 {
		t.Fatal("orientation not parsed")
	}
	av, err := ProcessAvatar(src)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"large": av.Large, "small": av.Small} {
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || format != "jpeg" {
			t.Fatalf("%s: %v %s", name, err, format)
		}
		want := map[string]int{"large": 512, "small": 128}[name]
		if cfg.Width != want || cfg.Height != want {
			t.Fatalf("%s: %dx%d", name, cfg.Width, cfg.Height)
		}
		if bytes.Contains(b, []byte("Exif")) || bytes.Contains(b, []byte("GPS")) {
			t.Fatalf("%s still contains metadata", name)
		}
	}
}

func TestProcessAvatarAppliesRotation(t *testing.T) {
	// A 400x200 photo taken with the phone turned: EXIF 6 means "rotate 90
	// degrees clockwise to display". Upright, red is on top, blue below.
	av, err := ProcessAvatar(withExif(encodeJPEGTest(t, halves(400, 200)), 6))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(av.Large))
	if err != nil {
		t.Fatal(err)
	}
	s := img.Bounds().Dx()
	top, bottom := img.At(s/2, s/8), img.At(s/2, s*7/8)
	if !isRed(top) || !isBlue(bottom) {
		t.Fatalf("rotation not applied: top=%v bottom=%v", top, bottom)
	}
}

func TestOrientationsKeepDimensionsConsistent(t *testing.T) {
	src := halves(40, 20)
	for o := 1; o <= 8; o++ {
		b := orient(src, o).Bounds()
		wantW, wantH := 40, 20
		if o >= 5 {
			wantW, wantH = 20, 40
		}
		if b.Dx() != wantW || b.Dy() != wantH {
			t.Fatalf("orientation %d: %dx%d", o, b.Dx(), b.Dy())
		}
	}
}

func TestProcessAvatarAcceptsPNG(t *testing.T) {
	var buf bytes.Buffer
	_ = png.Encode(&buf, halves(300, 300))
	if _, err := ProcessAvatar(buf.Bytes()); err != nil {
		t.Fatal(err)
	}
}

// pngHeader builds a PNG whose header claims w x h, without pixel data.
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2 // 8-bit RGB
	chunk := append([]byte("IHDR"), ihdr...)
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

func TestProcessAvatarRejects(t *testing.T) {
	var tiny bytes.Buffer
	_ = png.Encode(&tiny, halves(32, 32))
	cases := map[string][]byte{
		"garbage":            []byte("definitely not an image"),
		"gif-like":           []byte("GIF89a......"),
		"too small":          tiny.Bytes(),
		"decompression bomb": pngHeader(50000, 50000),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ProcessAvatar(data); !errors.Is(err, ErrUnsupportedImage) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestProcessCoverKeepsAspect(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, src, nil)
	c, err := ProcessCover(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"large": c.Large, "thumb": c.Thumb} {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		want := map[string][2]int{"large": {1600, 800}, "thumb": {480, 240}}[name]
		if cfg.Width != want[0] || cfg.Height != want[1] {
			t.Errorf("%s = %dx%d, want %v", name, cfg.Width, cfg.Height, want)
		}
	}
}
