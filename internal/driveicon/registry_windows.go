package driveicon

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const drivesKey = `Software\Classes\Applications\Explorer.exe\Drives`

var (
	procSHChangeNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")
)

const (
	shcneAssocChanged = 0x08000000
	shcnfIDList       = 0x0000
)

// Manager writes icon files to Dir and points drive letters at them.
type Manager struct {
	Dir string // e.g. %APPDATA%\wintp\icons
}

func (m *Manager) owns(path string) bool {
	rel, err := filepath.Rel(m.Dir, path)
	return err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// Set assigns spec as drive letter's icon, rendering it to an .ico in Dir
// named after id. Off clears the icon instead. A custom icon the user set
// for that letter outside wintp is left alone.
func (m *Manager) Set(letter, id string, spec Spec) error {
	if spec.Off {
		return m.Clear(letter)
	}
	letter, err := normLetter(letter)
	if err != nil {
		return err
	}
	if cur, ok := current(letter); ok && !m.owns(cur) {
		return nil
	}
	ico, err := spec.ICO()
	if err != nil {
		return err
	}
	// The content hash is part of the name: Explorer caches icons by path,
	// so a changed icon must get a new path to show up.
	path, err := m.write(safeName(id), ico)
	if err != nil {
		return err
	}
	m.removeStale(safeName(id), path)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, drivesKey+`\`+letter+`\DefaultIcon`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("", path); err != nil {
		return err
	}
	refresh()
	return nil
}

// Import converts a user-picked image into an icon kept in Dir, so the
// drive icon survives the original file being moved, and returns its path.
func (m *Manager) Import(src string) (string, error) {
	ico, err := ICOFromFile(src)
	if err != nil {
		return "", err
	}
	return m.write("custom", ico)
}

func (m *Manager) write(prefix string, ico []byte) (string, error) {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return "", err
	}
	sum := sha256.Sum256(ico)
	path := filepath.Join(m.Dir, fmt.Sprintf("%s-%x.ico", prefix, sum[:4]))
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	return path, os.WriteFile(path, ico, 0o644)
}

// removeStale deletes earlier renders for the same connection.
func (m *Manager) removeStale(prefix, keep string) {
	old, _ := filepath.Glob(filepath.Join(m.Dir, prefix+"-*.ico"))
	for _, p := range old {
		if p != keep {
			_ = os.Remove(p)
		}
	}
}

// Clear removes letter's icon if wintp set it.
func (m *Manager) Clear(letter string) error {
	letter, err := normLetter(letter)
	if err != nil {
		return err
	}
	cur, ok := current(letter)
	if !ok || !m.owns(cur) {
		return nil
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, drivesKey+`\`+letter+`\DefaultIcon`); err != nil &&
		!errors.Is(err, registry.ErrNotExist) {
		return err
	}
	// Drop the letter's key too unless something else lives under it.
	_ = registry.DeleteKey(registry.CURRENT_USER, drivesKey+`\`+letter)
	refresh()
	return nil
}

// ClearAll removes every drive icon wintp set, e.g. ones left behind when
// the app was killed while drives were mounted.
func (m *Manager) ClearAll() {
	k, err := registry.OpenKey(registry.CURRENT_USER, drivesKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	letters, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, l := range letters {
		_ = m.Clear(l)
	}
}

func current(letter string) (string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, drivesKey+`\`+letter+`\DefaultIcon`, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("")
	return v, err == nil && v != ""
}

func normLetter(l string) (string, error) {
	l = strings.ToUpper(strings.TrimRight(l, `:\`))
	if len(l) != 1 || l[0] < 'A' || l[0] > 'Z' {
		return "", fmt.Errorf("bad drive letter %q", l)
	}
	return l, nil
}

func safeName(id string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return '_'
	}, id)
}

// refresh tells Explorer to re-read icons.
func refresh() {
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}
