package ui

import (
	"errors"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver"

	"wintp/internal/nativedlg"
)

// pickFolder shows the Windows folder picker over win, starting in start
// when that folder exists, and calls done with the choice on the UI thread.
// Must be called on the UI thread.
func pickFolder(win fyne.Window, title, start string, done func(path string)) {
	opts := nativedlg.Options{Owner: hwnd(win), Title: title, Folder: existingDir(start)}
	pick(win, func() (string, error) { return nativedlg.PickFolder(opts) }, done)
}

// pickFile shows the Windows open-file picker; see pickFolder.
func pickFile(win fyne.Window, title, start string, filters []nativedlg.Filter, done func(path string)) {
	opts := nativedlg.Options{Owner: hwnd(win), Title: title, Folder: existingDir(start), Filters: filters}
	pick(win, func() (string, error) { return nativedlg.PickFile(opts) }, done)
}

// pick runs a (blocking) native dialog off the UI thread. The owner window
// is disabled while it is open, so it behaves as a modal dialog.
func pick(win fyne.Window, show func() (string, error), done func(string)) {
	go func() {
		path, err := show()
		fyne.Do(func() {
			switch {
			case err == nil:
				done(path)
			case !errors.Is(err, nativedlg.ErrCancelled):
				dialog.ShowError(err, win)
			}
		})
	}()
}

// hwnd returns win's native window handle, or 0.
func hwnd(win fyne.Window) uintptr {
	var h uintptr
	if nw, ok := win.(driver.NativeWindow); ok {
		nw.RunNative(func(ctx any) {
			if c, ok := ctx.(driver.WindowsWindowContext); ok {
				h = c.HWND
			}
		})
	}
	return h
}

// existingDir returns p if it is a directory, else its parent if that is,
// else "".
func existingDir(p string) string {
	for _, d := range []string{p, filepath.Dir(p)} {
		if d == "" || d == "." {
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			return d
		}
	}
	return ""
}
