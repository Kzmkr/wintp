package ui

import (
	"image/color"
	"testing"

	"wintp/internal/driveicon"
	"wintp/internal/store"
)

func TestIconChoiceConfigRoundTrip(t *testing.T) {
	cfg := map[string]string{"host": "nas"}
	IconChoice{Glyph: "photos", Color: "#fb7185", File: "ignored.ico"}.WriteConfig(cfg)
	if cfg[store.ConfigKeyIconFile] != "" {
		t.Error("file stored although a glyph was chosen")
	}
	got := IconChoiceFrom(cfg)
	if got != (IconChoice{Glyph: "photos", Color: "#fb7185"}) {
		t.Errorf("round trip = %+v", got)
	}
	IconChoice{}.WriteConfig(cfg)
	for _, k := range []string{store.ConfigKeyIcon, store.ConfigKeyIconColor, store.ConfigKeyIconFile} {
		if _, ok := cfg[k]; ok {
			t.Errorf("automatic choice left %s behind", k)
		}
	}
	if cfg["host"] != "nas" {
		t.Error("unrelated config changed")
	}
}

func TestIconChoiceSpec(t *testing.T) {
	auto := color.NRGBA{1, 2, 3, 255}
	cases := []struct {
		in   IconChoice
		want driveicon.Spec
	}{
		{IconChoice{}, driveicon.Spec{Glyph: driveicon.Cloud, Color: auto}},
		{IconChoice{Color: "#ff0000"}, driveicon.Spec{Glyph: driveicon.Cloud, Color: color.NRGBA{255, 0, 0, 255}}},
		{IconChoice{Glyph: "music"}, driveicon.Spec{Glyph: driveicon.Music, Color: auto}},
		{IconChoice{Glyph: "off"}, driveicon.Spec{Glyph: driveicon.Cloud, Color: auto, Off: true}},
		{IconChoice{Glyph: "file", File: `C:\i.ico`}, driveicon.Spec{Glyph: driveicon.Cloud, Color: auto, File: `C:\i.ico`}},
		{IconChoice{Glyph: "file"}, driveicon.Spec{Glyph: driveicon.Cloud, Color: auto, Off: true}},
	}
	for _, c := range cases {
		if got := c.in.Spec(driveicon.Cloud, auto); got != c.want {
			t.Errorf("%+v: got %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestDriveIconSpecAutomatic(t *testing.T) {
	sftp := &store.Connection{Provider: "sftp", Config: map[string]string{store.ConfigKeyUIType: "sftp"}}
	if s := DriveIconSpec(sftp, false); s.Glyph != driveicon.Server {
		t.Errorf("sftp auto glyph = %s", s.Glyph)
	}
	gdrive := &store.Connection{Provider: "drive", Config: map[string]string{store.ConfigKeyUIType: "gdrive"}}
	if s := DriveIconSpec(gdrive, false); s.Glyph != driveicon.Cloud {
		t.Errorf("gdrive auto glyph = %s", s.Glyph)
	}
	if s := DriveIconSpec(sftp, true); s.Glyph != driveicon.Phone {
		t.Errorf("phone auto glyph = %s", s.Glyph)
	}
}
