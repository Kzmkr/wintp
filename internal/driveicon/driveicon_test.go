package driveicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestICOHasEverySizeAsPNG(t *testing.T) {
	data, err := ICO(Cloud, color.NRGBA{0x38, 0xbd, 0xf8, 0xff})
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	if le.Uint16(data[0:]) != 0 || le.Uint16(data[2:]) != 1 || int(le.Uint16(data[4:])) != len(sizes) {
		t.Fatalf("bad ICONDIR % x", data[:6])
	}
	for i, want := range sizes {
		e := data[6+16*i:]
		w := int(e[0])
		if w == 0 {
			w = 256
		}
		size, off := le.Uint32(e[8:]), le.Uint32(e[12:])
		img, err := png.Decode(bytes.NewReader(data[off : off+size]))
		if err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
		if w != want || img.Bounds().Dx() != want || img.Bounds().Dy() != want {
			t.Fatalf("entry %d: header %d, image %v, want %d", i, w, img.Bounds(), want)
		}
	}
}

func TestRenderIsTransparentOutsideTheTile(t *testing.T) {
	for _, g := range Glyphs {
		img, err := Render(g.ID, color.NRGBA{0x81, 0x8c, 0xf8, 0xff}, 64)
		if err != nil {
			t.Fatal(err)
		}
		if a := img.NRGBAAt(0, 0).A; a != 0 {
			t.Errorf("%s: corner alpha = %d, want 0", g.ID, a)
		}
		if a := img.NRGBAAt(32, 4).A; a == 0 {
			t.Errorf("%s: tile edge is transparent", g.ID)
		}
		// The glyph must actually draw something white in the middle area.
		white := 0
		for y := 16; y < 48; y++ {
			for x := 16; x < 48; x++ {
				if c := img.NRGBAAt(x, y); c.R > 240 && c.G > 240 && c.B > 240 {
					white++
				}
			}
		}
		if white < 40 {
			t.Errorf("%s: glyph is missing (%d white pixels)", g.ID, white)
		}
	}
}

func TestCustomImageBecomesICO(t *testing.T) {
	// A wide PNG: it must be fitted (letterboxed), not stretched.
	src := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			src.SetNRGBA(x, y, color.NRGBA{200, 30, 30, 255})
		}
	}
	path := filepath.Join(t.TempDir(), "logo.png")
	f, _ := os.Create(path)
	_ = png.Encode(f, src)
	f.Close()

	ico, err := ICOFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := DecodeICO(ico)
	if err != nil {
		t.Fatal(err)
	}
	n := img.(*image.NRGBA)
	if n.Bounds().Dx() != 256 {
		t.Fatalf("largest entry is %v", n.Bounds())
	}
	if n.NRGBAAt(128, 10).A != 0 || n.NRGBAAt(128, 128).A != 255 {
		t.Fatal("image was not letterboxed into the square")
	}
	// An .ico is kept byte for byte.
	icoPath := filepath.Join(t.TempDir(), "a.ico")
	_ = os.WriteFile(icoPath, ico, 0o644)
	again, err := ICOFromFile(icoPath)
	if err != nil || !bytes.Equal(again, ico) {
		t.Fatalf("ico not passed through: %v", err)
	}
	// Not an image.
	bad := filepath.Join(t.TempDir(), "notes.png")
	_ = os.WriteFile(bad, []byte("hello"), 0o644)
	if _, err := ICOFromFile(bad); err == nil {
		t.Fatal("accepted a non-image")
	}
}

func TestDecodeBitmapICOEntry(t *testing.T) {
	// 2x2 32-bit DIB entry: bottom-up rows, height doubled, then AND mask.
	le := binary.LittleEndian
	dib := make([]byte, 40)
	le.PutUint32(dib[0:], 40)
	le.PutUint32(dib[4:], 2)
	le.PutUint32(dib[8:], 4)
	le.PutUint16(dib[12:], 1)
	le.PutUint16(dib[14:], 32)
	// bottom row (y=1): blue, transparent; top row (y=0): red, green
	dib = append(dib, 255, 0, 0, 255, 0, 0, 0, 0, 0, 0, 255, 255, 0, 255, 0, 255)
	dib = append(dib, make([]byte, 8)...) // mask
	var ico bytes.Buffer
	_ = binary.Write(&ico, le, [3]uint16{0, 1, 1})
	_ = binary.Write(&ico, le, struct {
		W, H, C, R uint8
		P, B       uint16
		S, O       uint32
	}{2, 2, 0, 0, 1, 32, uint32(len(dib)), 22})
	ico.Write(dib)

	img, err := DecodeICO(ico.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	n := img.(*image.NRGBA)
	want := map[[2]int]color.NRGBA{
		{0, 0}: {255, 0, 0, 255}, {1, 0}: {0, 255, 0, 255},
		{0, 1}: {0, 0, 255, 255}, {1, 1}: {0, 0, 0, 0},
	}
	for p, c := range want {
		if got := n.NRGBAAt(p[0], p[1]); got != c {
			t.Errorf("pixel %v = %v, want %v", p, got, c)
		}
	}
}

func TestParseColor(t *testing.T) {
	c, ok := ParseColor("#3b82F6")
	if !ok || c != (color.NRGBA{0x3b, 0x82, 0xf6, 0xff}) || FormatColor(c) != "#3b82f6" {
		t.Fatalf("ParseColor = %v %v", c, ok)
	}
	for _, bad := range []string{"", "3b82f6", "#3b82f", "#zzzzzz"} {
		if _, ok := ParseColor(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}
