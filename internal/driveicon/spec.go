package driveicon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // registered for custom icon images
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
)

// Spec is a drive's icon: a generated glyph tile, a custom image, or Off
// (Windows' standard drive icon).
type Spec struct {
	Glyph Glyph
	Color color.NRGBA
	File  string // custom .ico/.png/.jpg; takes precedence over Glyph
	Off   bool
}

// ICO returns the icon file contents for s.
func (s Spec) ICO() ([]byte, error) {
	if s.File != "" {
		return ICOFromFile(s.File)
	}
	return ICO(s.Glyph, s.Color)
}

// Preview renders s at size x size for display in the app. Off has no
// preview (nil, nil).
func (s Spec) Preview(size int) (image.Image, error) {
	switch {
	case s.Off:
		return nil, nil
	case s.File != "":
		img, err := decodeFile(s.File)
		if err != nil {
			return nil, err
		}
		return fit(img, size), nil
	default:
		return Render(s.Glyph, s.Color, size)
	}
}

const maxImageFile = 16 << 20

// decodeFile loads a custom icon image (.ico or any registered format).
func decodeFile(path string) (image.Image, error) {
	data, err := readLimited(path)
	if err != nil {
		return nil, err
	}
	if isICO(data) {
		return DecodeICO(data)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%s: not a supported image (use .ico, .png or .jpg)", filepath.Base(path))
	}
	return img, nil
}

func readLimited(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > maxImageFile {
		return nil, fmt.Errorf("%s is too large for an icon", filepath.Base(path))
	}
	return os.ReadFile(path)
}

// ICOFromFile turns a custom image into icon file contents. .ico files are
// used as they are; other images are fitted into a square and scaled to
// every icon size.
func ICOFromFile(path string) ([]byte, error) {
	data, err := readLimited(path)
	if err != nil {
		return nil, err
	}
	if isICO(data) {
		if _, err := DecodeICO(data); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		return data, nil
	}
	img, err := decodeFile(path)
	if err != nil {
		return nil, err
	}
	var pngs [][]byte
	for _, s := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, fit(img, s)); err != nil {
			return nil, err
		}
		pngs = append(pngs, buf.Bytes())
	}
	return packICO(pngs), nil
}

// fit scales img to fit a size x size square, centred on transparency.
func fit(img image.Image, size int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return out
	}
	w, h := size, size
	if b.Dx() > b.Dy() {
		h = max(1, size*b.Dy()/b.Dx())
	} else {
		w = max(1, size*b.Dx()/b.Dy())
	}
	x, y := (size-w)/2, (size-h)/2
	draw.CatmullRom.Scale(out, image.Rect(x, y, x+w, y+h), img, b, draw.Over, nil)
	return out
}

func isICO(data []byte) bool {
	return len(data) >= 6 && binary.LittleEndian.Uint16(data[0:]) == 0 && binary.LittleEndian.Uint16(data[2:]) == 1
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// DecodeICO returns the largest image in an .ico file. PNG entries and
// 32/24-bit bitmap entries are supported.
func DecodeICO(data []byte) (image.Image, error) {
	if !isICO(data) {
		return nil, errors.New("not an icon file")
	}
	le := binary.LittleEndian
	n := int(le.Uint16(data[4:]))
	best, bestW := -1, 0
	for i := range n {
		e := 6 + 16*i
		if e+16 > len(data) {
			break
		}
		w := int(data[e])
		if w == 0 {
			w = 256
		}
		if w > bestW {
			best, bestW = i, w
		}
	}
	if best < 0 {
		return nil, errors.New("icon file has no images")
	}
	e := 6 + 16*best
	size, off := int(le.Uint32(data[e+8:])), int(le.Uint32(data[e+12:]))
	if off < 0 || size <= 0 || off+size > len(data) {
		return nil, errors.New("icon file is damaged")
	}
	entry := data[off : off+size]
	if bytes.HasPrefix(entry, pngMagic) {
		return png.Decode(bytes.NewReader(entry))
	}
	return decodeDIB(entry)
}

// decodeDIB decodes a bitmap icon entry: BITMAPINFOHEADER, bottom-up
// pixel rows (height counts the colour and mask halves), then the AND mask.
func decodeDIB(b []byte) (image.Image, error) {
	le := binary.LittleEndian
	if len(b) < 40 {
		return nil, errors.New("icon image is damaged")
	}
	hdr := int(le.Uint32(b[0:]))
	w, h := int(int32(le.Uint32(b[4:]))), int(int32(le.Uint32(b[8:])))/2
	bpp := int(le.Uint16(b[14:]))
	if w <= 0 || h <= 0 || w > 1024 || h > 1024 || (bpp != 32 && bpp != 24) {
		return nil, fmt.Errorf("unsupported icon image (%d-bit)", bpp)
	}
	stride := (w*bpp/8 + 3) &^ 3
	maskStride := ((w+7)/8 + 3) &^ 3
	pix := b[hdr:]
	if len(pix) < stride*h {
		return nil, errors.New("icon image is damaged")
	}
	mask := pix[stride*h:]
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		row := pix[(h-1-y)*stride:]
		for x := range w {
			p := row[x*bpp/8:]
			a := uint8(255)
			if bpp == 32 {
				a = p[3]
			} else if len(mask) >= maskStride*h {
				if mask[(h-1-y)*maskStride+x/8]&(0x80>>(x%8)) != 0 {
					a = 0
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{R: p[2], G: p[1], B: p[0], A: a})
		}
	}
	return img, nil
}

// packICO assembles PNG images (one per entry in sizes) into an .ico.
func packICO(pngs [][]byte) []byte {
	var out bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&out, le, [3]uint16{0, 1, uint16(len(pngs))}) // ICONDIR
	offset := 6 + 16*len(pngs)
	for i, data := range pngs {
		dim := uint8(sizes[i]) // 256 is stored as 0
		_ = binary.Write(&out, le, struct {
			W, H, Colors, Reserved uint8
			Planes, BitCount       uint16
			Size, Offset           uint32
		}{dim, dim, 0, 0, 1, 32, uint32(len(data)), uint32(offset)})
		offset += len(data)
	}
	for _, data := range pngs {
		out.Write(data)
	}
	return out.Bytes()
}

// ParseColor reads "#rrggbb".
func ParseColor(s string) (color.NRGBA, bool) {
	var c color.NRGBA
	if len(s) != 7 || s[0] != '#' {
		return c, false
	}
	if _, err := fmt.Sscanf(strings.ToLower(s[1:]), "%02x%02x%02x", &c.R, &c.G, &c.B); err != nil {
		return c, false
	}
	c.A = 0xff
	return c, true
}

// FormatColor writes "#rrggbb".
func FormatColor(c color.NRGBA) string { return hex(c) }
