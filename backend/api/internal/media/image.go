package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // register PNG decoding

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register WebP decoding
)

// Image limits. A small file can declare enormous dimensions (a
// "decompression bomb"), so dimensions are checked before decoding.
const (
	MaxImageBytes  = 10 << 20 // 10 MiB upload limit
	maxImageSide   = 8000
	maxImagePixels = 40_000_000
	minImageSide   = 64
)

// ErrUnsupportedImage is returned for anything that is not a usable JPEG,
// PNG or WebP image.
var ErrUnsupportedImage = errors.New("unsupported or invalid image")

// Avatar holds the processed square renditions, JPEG-encoded.
type Avatar struct {
	Large []byte // 512 x 512 (or the source size if smaller)
	Small []byte // 128 x 128
}

// ProcessAvatar validates an uploaded photo, applies the camera's EXIF
// orientation, crops it to a centred square and produces two sizes.
// Re-encoding drops all metadata, including GPS location from phone photos.
func ProcessAvatar(data []byte) (Avatar, error) {
	img, err := decode(data)
	if err != nil {
		return Avatar{}, err
	}
	img = orient(img, exifOrientation(data))
	sq := cropSquare(img)
	side := sq.Bounds().Dx()

	large, err := encodeJPEG(resize(sq, min(side, 512)))
	if err != nil {
		return Avatar{}, err
	}
	small, err := encodeJPEG(resize(sq, min(side, 128)))
	if err != nil {
		return Avatar{}, err
	}
	return Avatar{Large: large, Small: small}, nil
}

// Cover holds a catalog photo at two widths, aspect ratio kept, JPEG.
type Cover struct {
	Large []byte // at most 1600 px on the long side
	Thumb []byte // 480 px wide (or the source width if smaller)
}

// ProcessCover prepares a place or experience photo: upright, metadata
// removed, two sizes.
func ProcessCover(data []byte) (Cover, error) {
	img, err := decode(data)
	if err != nil {
		return Cover{}, err
	}
	img = orient(img, exifOrientation(data))
	large, err := encodeJPEG(fit(img, 1600))
	if err != nil {
		return Cover{}, err
	}
	b := img.Bounds()
	tw := min(b.Dx(), 480)
	thumb := image.NewRGBA(image.Rect(0, 0, tw, max(1, b.Dy()*tw/b.Dx())))
	draw.CatmullRom.Scale(thumb, thumb.Bounds(), img, b, draw.Src, nil)
	small, err := encodeJPEG(thumb)
	if err != nil {
		return Cover{}, err
	}
	return Cover{Large: large, Thumb: small}, nil
}

// fit scales img down so its long side is at most limit.
func fit(img image.Image, limit int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= limit && h <= limit {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
		return dst
	}
	if w >= h {
		w, h = limit, max(1, h*limit/w)
	} else {
		w, h = max(1, w*limit/h), limit
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

func decode(data []byte) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupportedImage
	}
	if format != "jpeg" && format != "png" && format != "webp" {
		return nil, ErrUnsupportedImage
	}
	if cfg.Width > maxImageSide || cfg.Height > maxImageSide || cfg.Width*cfg.Height > maxImagePixels {
		return nil, fmt.Errorf("%w: image is larger than %d x %d", ErrUnsupportedImage, maxImageSide, maxImageSide)
	}
	if cfg.Width < minImageSide || cfg.Height < minImageSide {
		return nil, fmt.Errorf("%w: image is smaller than %d x %d", ErrUnsupportedImage, minImageSide, minImageSide)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupportedImage
	}
	return img, nil
}

func cropSquare(img image.Image) image.Image {
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	x0 := b.Min.X + (b.Dx()-side)/2
	y0 := b.Min.Y + (b.Dy()-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(dst, dst.Bounds(), img, image.Pt(x0, y0), draw.Src)
	return dst
}

func resize(img image.Image, side int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// orient applies an EXIF orientation (1-8) so the image displays upright.
func orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 { // orientations 5-8 swap width and height
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var sx, sy int
			switch o {
			case 2: // mirrored horizontally
				sx, sy = w-1-x, y
			case 3: // rotated 180
				sx, sy = w-1-x, h-1-y
			case 4: // mirrored vertically
				sx, sy = x, h-1-y
			case 5: // transposed
				sx, sy = y, x
			case 6: // rotated 90 clockwise to display
				sx, sy = y, h-1-x
			case 7: // transversed
				sx, sy = w-1-y, h-1-x
			case 8: // rotated 90 counter-clockwise to display
				sx, sy = w-1-y, x
			}
			dst.Set(x, y, img.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst
}

// exifOrientation reads the Orientation tag (0x0112) from a JPEG's EXIF
// segment. It returns 1 (normal) when absent or unreadable.
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan / end of image
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(t[2:4]) != 42 {
		return 1
	}
	ifd := int(bo.Uint32(t[4:8]))
	if ifd+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[ifd : ifd+2]))
	for k := 0; k < n; k++ {
		e := ifd + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:e+2]) == 0x0112 && bo.Uint16(t[e+2:e+4]) == 3 { // SHORT
			if v := int(bo.Uint16(t[e+8 : e+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
