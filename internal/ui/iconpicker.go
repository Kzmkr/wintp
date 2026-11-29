package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"wintp/internal/driveicon"
	"wintp/internal/nativedlg"
	"wintp/internal/store"
)

// Special IconChoice.Glyph values besides driveicon glyph names.
const (
	iconAuto = ""     // pick from the provider
	iconFile = "file" // custom image in File
	iconOff  = "off"  // Windows' standard drive icon
)

// IconChoice is the user's drive icon setting, stored in Connection.Config.
type IconChoice struct {
	Glyph string // iconAuto, iconFile, iconOff or a driveicon.Glyph
	Color string // "#rrggbb", or "" for automatic
	File  string // custom icon (a copy kept by wintp) when Glyph == iconFile
}

// IconChoiceFrom reads the setting from a connection config.
func IconChoiceFrom(cfg map[string]string) IconChoice {
	return IconChoice{Glyph: cfg[store.ConfigKeyIcon], Color: cfg[store.ConfigKeyIconColor],
		File: cfg[store.ConfigKeyIconFile]}
}

// WriteConfig stores the setting in a connection config.
func (c IconChoice) WriteConfig(cfg map[string]string) {
	set := func(k, v string) {
		if v == "" {
			delete(cfg, k)
		} else {
			cfg[k] = v
		}
	}
	set(store.ConfigKeyIcon, c.Glyph)
	set(store.ConfigKeyIconColor, c.Color)
	file := ""
	if c.Glyph == iconFile {
		file = c.File
	}
	set(store.ConfigKeyIconFile, file)
}

// Spec resolves the choice, filling automatic parts from autoGlyph/autoColor.
func (c IconChoice) Spec(autoGlyph driveicon.Glyph, autoColor color.NRGBA) driveicon.Spec {
	s := driveicon.Spec{Glyph: autoGlyph, Color: autoColor}
	if col, ok := driveicon.ParseColor(c.Color); ok {
		s.Color = col
	}
	switch c.Glyph {
	case iconAuto:
	case iconOff:
		s.Off = true
	case iconFile:
		if c.File == "" {
			s.Off = true
		}
		s.File = c.File
	default:
		s.Glyph = driveicon.Glyph(c.Glyph)
	}
	return s
}

// autoIcon picks the glyph and colour for a provider: a server for file
// transfer protocols, a cloud otherwise, in the sidebar badge colour.
func autoIcon(def *ProviderDef) (driveicon.Glyph, color.NRGBA) {
	glyph := driveicon.Cloud
	if def != nil && def.Group == "File Transfer" {
		glyph = driveicon.Server
	}
	return glyph, badgeHue(badgeFor(def))
}

// phoneAutoIcon is the phone drive's automatic icon, matching its sidebar row.
func phoneAutoIcon() (driveicon.Glyph, color.NRGBA) { return driveicon.Phone, badgeHue("PH") }

// DriveIconSpec resolves the icon to show for conn's drive.
func DriveIconSpec(conn *store.Connection, isPhone bool) driveicon.Spec {
	g, c := autoIcon(providerForConn(conn))
	if isPhone {
		g, c = phoneAutoIcon()
	}
	return IconChoiceFrom(conn.Config).Spec(g, c)
}

// iconImageFilters are the image types a custom drive icon can use.
var iconImageFilters = []nativedlg.Filter{
	{Name: "Icons and images", Pattern: "*.ico;*.png;*.jpg;*.jpeg;*.gif"},
	{Name: "All files", Pattern: "*.*"},
}

// iconColors are the swatches offered, after "automatic".
var iconColors = append(append([]color.NRGBA{}, badgeHues...),
	color.NRGBA{R: 0x94, G: 0xa3, B: 0xb8, A: 0xff}) // slate

// ---------------------------------------------------------------------------
// iconPicker
// ---------------------------------------------------------------------------

const (
	iconTileSize   = 36
	iconRenderSize = 72 // rendered at 2x for crisp display
)

var iconTileStyle = surfaceStyle{
	hover:       color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x0a},
	selFill:     withAlpha(colAccent, 0x1c),
	stroke:      color.Transparent,
	selStroke:   colAccent,
	radius:      8,
	strokeWidth: 1.5,
}

type iconPicker struct {
	root      fyne.CanvasObject
	OnChanged func(IconChoice)

	auto     func() (driveicon.Glyph, color.NRGBA)
	doImport func(path string) (string, error)
	win      func() fyne.Window

	value    IconChoice
	preview  *canvas.Image
	offIcon  *widget.Icon
	caption  *widget.Label
	tiles    map[string]*tapSurface
	images   map[string]*canvas.Image
	swatches map[string]*tapSurface
}

func newIconPicker(auto func() (driveicon.Glyph, color.NRGBA),
	doImport func(string) (string, error), win func() fyne.Window) *iconPicker {
	p := &iconPicker{auto: auto, doImport: doImport, win: win,
		tiles: map[string]*tapSurface{}, images: map[string]*canvas.Image{},
		swatches: map[string]*tapSurface{}}

	p.preview = canvas.NewImageFromImage(nil)
	p.preview.FillMode = canvas.ImageFillContain
	p.preview.SetMinSize(fyne.NewSize(64, 64))
	p.offIcon = widget.NewIcon(theme.StorageIcon())
	p.caption = widget.NewLabel("")
	p.caption.SizeName = theme.SizeNameCaptionText
	p.caption.Importance = widget.LowImportance
	p.caption.Wrapping = fyne.TextWrapWord

	previewBg := canvas.NewRectangle(colInput)
	previewBg.CornerRadius = 12
	previewBox := container.NewGridWrap(fyne.NewSize(88, 88),
		container.NewStack(previewBg, container.NewCenter(container.NewStack(p.preview,
			container.NewGridWrap(fyne.NewSize(48, 48), p.offIcon)))))

	tiles := container.NewGridWrap(fyne.NewSize(64, 62))
	tiles.Add(p.tile(iconAuto, "Auto"))
	for _, g := range driveicon.Glyphs {
		tiles.Add(p.tile(string(g.ID), g.Name))
	}
	tiles.Add(p.tile(iconFile, "Image…"))
	tiles.Add(p.tile(iconOff, "Off"))

	swatches := hbox(6, p.swatch("", nil))
	for _, c := range iconColors {
		swatches.Add(p.swatch(driveicon.FormatColor(c), c))
	}

	p.root = vbox(10,
		container.NewBorder(nil, nil, inset(0, 0, 0, 14, container.NewCenter(previewBox)), nil,
			container.NewVBox(layout.NewSpacer(), vbox(8, swatches, unpadded(p.caption)), layout.NewSpacer())),
		tiles,
	)
	p.Set(IconChoice{})
	return p
}

// tile is one selectable icon style.
func (p *iconPicker) tile(id, name string) fyne.CanvasObject {
	img := canvas.NewImageFromImage(nil)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(iconTileSize, iconTileSize))
	p.images[id] = img
	var pic fyne.CanvasObject = img
	switch id {
	case iconOff:
		pic = container.NewGridWrap(fyne.NewSize(iconTileSize, iconTileSize), widget.NewIcon(theme.StorageIcon()))
	case iconFile:
		pic = container.NewStack(img,
			container.NewGridWrap(fyne.NewSize(iconTileSize, iconTileSize), widget.NewIcon(theme.FolderOpenIcon())))
	}
	lbl := newText(name, 10.5, colMuted, false)
	lbl.Alignment = fyne.TextAlignCenter
	content := inset(5, 4, 2, 2, vbox(3, container.NewCenter(pic), lbl))
	s := newTapSurface(iconTileStyle, content, func() { p.choose(id) })
	p.tiles[id] = s
	return s
}

// swatch is one colour choice; c == nil is "automatic".
func (p *iconPicker) swatch(hexColor string, c color.Color) fyne.CanvasObject {
	style := surfaceStyle{radius: 12, strokeWidth: 2, stroke: colBorderHi, selStroke: colText,
		hover: colInput, selFill: colInput}
	var inner fyne.CanvasObject
	if c == nil {
		t := newText("A", 11, colMuted, true)
		inner = container.NewCenter(t)
	} else {
		dot := canvas.NewCircle(c)
		inner = inset(4, 4, 4, 4, dot)
	}
	s := newTapSurface(style, container.NewGridWrap(fyne.NewSize(24, 24), inner), func() {
		p.value.Color = hexColor
		p.changed()
	})
	p.swatches[hexColor] = s
	return s
}

func (p *iconPicker) choose(id string) {
	if id != iconFile {
		p.value.Glyph = id
		p.changed()
		return
	}
	pickFile(p.win(), "Choose an icon image", "", iconImageFilters, func(src string) {
		path, err := p.doImport(src)
		if err != nil {
			dialog.ShowError(err, p.win())
			return
		}
		p.value.Glyph, p.value.File = iconFile, path
		p.changed()
	})
}

func (p *iconPicker) changed() {
	p.Refresh()
	if p.OnChanged != nil {
		p.OnChanged(p.value)
	}
}

// Get returns the current choice.
func (p *iconPicker) Get() IconChoice { return p.value }

// Set shows a choice without firing OnChanged.
func (p *iconPicker) Set(c IconChoice) {
	p.value = c
	p.Refresh()
}

// Refresh re-renders the previews, e.g. after the provider (and so the
// automatic icon) changed.
func (p *iconPicker) Refresh() {
	autoGlyph, autoColor := p.auto()
	spec := p.value.Spec(autoGlyph, autoColor)
	colour := spec.Color

	for id, img := range p.images {
		var s driveicon.Spec
		switch id {
		case iconOff:
			continue
		case iconAuto:
			s = driveicon.Spec{Glyph: autoGlyph, Color: colour}
		case iconFile:
			if p.value.File == "" {
				img.Image = nil
				img.Refresh()
				continue
			}
			s = driveicon.Spec{File: p.value.File}
		default:
			s = driveicon.Spec{Glyph: driveicon.Glyph(id), Color: colour}
		}
		img.Image, _ = s.Preview(iconRenderSize)
		img.Refresh()
	}
	for id, t := range p.tiles {
		t.SetSelected(id == p.value.Glyph)
	}
	for hexColor, s := range p.swatches {
		s.SetSelected(hexColor == p.value.Color)
	}

	if spec.Off {
		p.preview.Image = nil
		p.offIcon.Show()
	} else {
		p.preview.Image, _ = spec.Preview(128)
		p.offIcon.Hide()
	}
	p.preview.Refresh()

	switch {
	case p.value.Glyph == iconOff:
		p.caption.SetText("Windows' standard drive icon.")
	case p.value.Glyph == iconFile:
		p.caption.SetText("Your image, shown in File Explorer while the drive is mounted. Colours apply to the built-in styles only.")
	default:
		p.caption.SetText("Shown in File Explorer while the drive is mounted.")
	}
}
