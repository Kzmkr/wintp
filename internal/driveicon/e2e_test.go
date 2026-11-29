//go:build e2e

package driveicon

import (
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// go test -tags e2e -run E2E ./internal/driveicon
// Needs WinFsp, ../../rclone.exe, E2E_MEDIA (folder to mount), E2E_SCRIPT
// (driveicon.ps1) and E2E_OUT (directory for the captured icons).
func TestE2EDriveIcon(t *testing.T) {
	m := &Manager{Dir: t.TempDir()}
	out := os.Getenv("E2E_OUT")
	grab := func(name string) {
		cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File",
			os.Getenv("E2E_SCRIPT"), "-Path", `X:\`, "-Out", filepath.Join(out, name), "-Size", "64")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("grab icon: %v\n%s", err, b)
		}
	}

	if err := m.Set("X", "e2e", Spec{Glyph: Phone, Color: color.NRGBA{0xfb, 0x71, 0x85, 0xff}}); err != nil {
		t.Fatal(err)
	}
	bin, _ := filepath.Abs("../../rclone.exe")
	mount := exec.Command(bin, "mount", os.Getenv("E2E_MEDIA"), "X:", "--no-console", "--volname", "Phone")
	if err := mount.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mount.Process.Kill(); _ = mount.Wait() }()
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(`X:\`); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	grab("icon_set.png")

	// Restyling a mounted drive must point Explorer at a new file (its icon
	// cache is keyed by path) and drop the old render.
	first, _ := current("X")
	if err := m.Set("X", "e2e", Spec{Glyph: Music, Color: color.NRGBA{0x34, 0xd3, 0x99, 0xff}}); err != nil {
		t.Fatal(err)
	}
	second, _ := current("X")
	if second == first {
		t.Fatal("restyled icon kept the same path")
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatalf("old render %s not removed", first)
	}
	grab("icon_restyled.png")

	// Off clears it.
	if err := m.Set("X", "e2e", Spec{Off: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := current("X"); ok {
		t.Fatal("Off left a registry entry")
	}
	if err := m.Set("X", "e2e", Spec{Glyph: Phone, Color: color.NRGBA{0xfb, 0x71, 0x85, 0xff}}); err != nil {
		t.Fatal(err)
	}

	if err := m.Clear("X"); err != nil {
		t.Fatal(err)
	}
	if _, ok := current("X"); ok {
		t.Fatal("registry entry still present after Clear")
	}
	grab("icon_cleared.png")
}
