// Package driveicon gives wintp's mounted drives their own icons in File
// Explorer.
//
// Windows reads a per-user drive icon from
// HKCU\Software\Classes\Applications\Explorer.exe\Drives\<letter>\DefaultIcon,
// which needs no admin rights. wintp renders an .ico per connection (a
// coloured tile matching the sidebar badge, with a phone, server or cloud
// glyph), points the drive letter at it while the drive is mounted, and
// removes the entry again on unmount so another device that later gets the
// same letter does not inherit the icon.
package driveicon

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
)

// Glyph names the picture drawn on a generated icon.
type Glyph string

const (
	Server   Glyph = "server"
	Cloud    Glyph = "cloud"
	Phone    Glyph = "phone"
	Folder   Glyph = "folder"
	Photos   Glyph = "photos"
	Music    Glyph = "music"
	Video    Glyph = "video"
	Work     Glyph = "work"
	Home     Glyph = "home"
	Code     Glyph = "code"
	Database Glyph = "database"
)

// Glyphs lists every glyph with its display name, in picker order.
var Glyphs = []struct {
	ID   Glyph
	Name string
}{
	{Server, "Server"}, {Cloud, "Cloud"}, {Phone, "Phone"}, {Folder, "Folder"},
	{Photos, "Photos"}, {Music, "Music"}, {Video, "Video"}, {Work, "Work"},
	{Home, "Home"}, {Code, "Code"}, {Database, "Database"},
}

// sizes are the icon sizes Explorer picks from across views and DPIs.
var sizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

const tileSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" width="256" height="256">
<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1">
<stop offset="0" stop-color="{light}"/><stop offset="1" stop-color="{dark}"/>
</linearGradient></defs>
<rect x="8" y="8" width="240" height="240" rx="56" ry="56" fill="url(#g)"/>
{glyph}
</svg>`

var glyphs = map[Glyph]string{
	Server: `<rect x="56" y="62" width="144" height="56" rx="14" ry="14" fill="#ffffff"/>
<rect x="56" y="138" width="144" height="56" rx="14" ry="14" fill="#ffffff"/>
<circle cx="84" cy="90" r="10" fill="{dark}"/>
<circle cx="84" cy="166" r="10" fill="{dark}"/>
<rect x="112" y="84" width="64" height="12" rx="6" ry="6" fill="{mid}"/>
<rect x="112" y="160" width="64" height="12" rx="6" ry="6" fill="{mid}"/>`,
	Cloud: `<path d="M 80 184 A 40 40 0 0 1 74 104.5 A 56 56 0 0 1 180 98 A 43 43 0 0 1 180 184 Z" fill="#ffffff"/>`,
	Phone: `<rect x="80" y="40" width="96" height="176" rx="20" ry="20" fill="#ffffff"/>
<rect x="92" y="60" width="72" height="124" rx="6" ry="6" fill="{dark}"/>
<rect x="112" y="194" width="32" height="8" rx="4" ry="4" fill="{dark}"/>`,
	Folder: `<path d="M 52 84 A 14 14 0 0 1 66 70 L 108 70 L 124 88 L 190 88 A 14 14 0 0 1 204 102 L 204 178 A 14 14 0 0 1 190 192 L 66 192 A 14 14 0 0 1 52 178 Z" fill="#ffffff"/>
<rect x="52" y="104" width="152" height="10" fill="{mid}"/>`,
	Photos: `<rect x="48" y="64" width="160" height="128" rx="16" ry="16" fill="#ffffff"/>
<path d="M 64 176 L 106 122 L 136 158 L 156 136 L 192 176 Z" fill="{dark}"/>
<circle cx="164" cy="98" r="14" fill="{mid}"/>`,
	Music: `<path d="M 104 80 L 196 60 L 196 88 L 104 108 Z" fill="#ffffff"/>
<rect x="104" y="80" width="16" height="100" fill="#ffffff"/>
<rect x="180" y="60" width="16" height="104" fill="#ffffff"/>
<circle cx="92" cy="180" r="26" fill="#ffffff"/>
<circle cx="168" cy="164" r="26" fill="#ffffff"/>`,
	Video: `<rect x="44" y="76" width="120" height="104" rx="18" ry="18" fill="#ffffff"/>
<path d="M 172 112 L 212 86 L 212 170 L 172 144 Z" fill="#ffffff"/>`,
	Work: `<rect x="100" y="60" width="56" height="44" rx="12" ry="12" fill="none" stroke="#ffffff" stroke-width="14"/>
<rect x="48" y="92" width="160" height="104" rx="16" ry="16" fill="#ffffff"/>
<rect x="48" y="132" width="160" height="10" fill="{mid}"/>
<rect x="116" y="124" width="24" height="26" rx="5" ry="5" fill="{dark}"/>`,
	Home: `<path d="M 128 52 L 212 126 L 188 126 L 188 200 L 148 200 L 148 156 L 108 156 L 108 200 L 68 200 L 68 126 L 44 126 Z" fill="#ffffff"/>`,
	// Solid outlines: the SVG rasterizer fills open stroked paths.
	Code: `<path d="M 106 72 L 122 88 L 82 128 L 122 168 L 106 184 L 50 128 Z" fill="#ffffff"/>
<path d="M 150 72 L 134 88 L 174 128 L 134 168 L 150 184 L 206 128 Z" fill="#ffffff"/>`,
	Database: `<rect x="64" y="72" width="128" height="112" fill="#ffffff"/>
<ellipse cx="128" cy="184" rx="64" ry="22" fill="#ffffff"/>
<ellipse cx="128" cy="72" rx="64" ry="22" fill="#ffffff" stroke="{mid}" stroke-width="6"/>
<path d="M 64 112 A 64 22 0 0 0 192 112" fill="none" stroke="{mid}" stroke-width="6"/>
<path d="M 64 150 A 64 22 0 0 0 192 150" fill="none" stroke="{mid}" stroke-width="6"/>`,
}

func hex(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func scale(c color.NRGBA, f float64) color.NRGBA {
	s := func(v uint8) uint8 { return uint8(min(255, float64(v)*f)) }
	return color.NRGBA{R: s(c.R), G: s(c.G), B: s(c.B), A: 0xff}
}

// SVG returns the icon artwork for glyph tinted with base.
func SVG(kind Glyph, base color.NRGBA) string {
	r := strings.NewReplacer(
		"{glyph}", glyphs[kind],
	)
	svg := r.Replace(tileSVG)
	return strings.NewReplacer(
		"{light}", hex(base),
		"{dark}", hex(scale(base, 0.55)),
		"{mid}", hex(scale(base, 0.8)),
	).Replace(svg)
}

// Render draws the icon at size x size pixels.
func Render(kind Glyph, base color.NRGBA, size int) (*image.NRGBA, error) {
	icon, err := oksvg.ReadIconStream(strings.NewReader(SVG(kind, base)))
	if err != nil {
		return nil, err
	}
	icon.SetTarget(0, 0, float64(size), float64(size))
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	scanner := rasterx.NewScannerGV(size, size, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(size, size, scanner), 1)
	// rasterx paints premultiplied RGBA; PNG wants straight alpha.
	out := image.NewNRGBA(img.Bounds())
	for y := range size {
		for x := range size {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out, nil
}

// ICO renders the icon at every size Explorer uses, as a multi-image .ico
// with PNG-compressed entries.
func ICO(kind Glyph, base color.NRGBA) ([]byte, error) {
	var pngs [][]byte
	for _, s := range sizes {
		img, err := Render(kind, base, s)
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
		pngs = append(pngs, buf.Bytes())
	}

	return packICO(pngs), nil
}
