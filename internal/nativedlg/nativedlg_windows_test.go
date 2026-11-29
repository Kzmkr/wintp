//go:build dialogtest

// Run with: go test -tags dialogtest ./internal/nativedlg

package nativedlg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These tests open the real dialog (it flashes on screen) and drive it
// like a user would: type into the file name box and press OK or Cancel.

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procFindWindowEx = user32.NewProc("FindWindowExW")
	procSendMessage  = user32.NewProc("SendMessageW")
	procPostMessage  = user32.NewProc("PostMessageW")
	procIsVisible    = user32.NewProc("IsWindowVisible")
)

const (
	wmSetText = 0x000C
	wmCommand = 0x0111
	idOK      = 1
	idCancel  = 2
)

// findDialog waits for a visible dialog window owned by this process, or
// returns 0. It runs on helper goroutines, so it must not call t.Fatal.
func findDialog() windows.HWND {
	pid := uint32(os.Getpid())
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var found windows.HWND
		cb := syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
			var p uint32
			_, _ = windows.GetWindowThreadProcessId(h, &p)
			if p != pid {
				return 1
			}
			buf := make([]uint16, 64)
			n, _ := windows.GetClassName(h, &buf[0], int32(len(buf)))
			vis, _, _ := procIsVisible.Call(uintptr(h))
			if windows.UTF16ToString(buf[:n]) == "#32770" && vis != 0 {
				found = h
				return 0
			}
			return 1
		})
		_ = windows.EnumWindows(cb, nil)
		if found != 0 {
			time.Sleep(300 * time.Millisecond) // let it finish initialising
			return found
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 0
}

func child(parent uintptr, class string) uintptr {
	c, _ := windows.UTF16PtrFromString(class)
	h, _, _ := procFindWindowEx.Call(parent, 0, uintptr(unsafe.Pointer(c)), 0)
	return h
}

// typeName puts text in the open-file dialog's "File name" box.
func typeName(dlg windows.HWND, text string) bool {
	edit := child(child(child(uintptr(dlg), "ComboBoxEx32"), "ComboBox"), "Edit")
	if edit == 0 {
		return false
	}
	p, _ := windows.UTF16PtrFromString(text)
	procSendMessage.Call(edit, wmSetText, 0, uintptr(unsafe.Pointer(p)))
	return true
}

// drive runs pick while act operates the dialog, failing (and never
// hanging) if the dialog cannot be found or operated.
func drive(t *testing.T, act func(dlg windows.HWND) bool, pick func() (string, error)) (string, error) {
	t.Helper()
	acted := make(chan bool, 1)
	go func() {
		dlg := findDialog()
		ok := dlg != 0 && act(dlg)
		if dlg != 0 && !ok {
			press(dlg, idCancel)
		}
		acted <- ok
	}()
	type res struct {
		p   string
		err error
	}
	done := make(chan res, 1)
	go func() { p, err := pick(); done <- res{p, err} }()
	select {
	case r := <-done:
		if !<-acted {
			t.Fatal("could not operate the dialog")
		}
		return r.p, r.err
	case <-time.After(20 * time.Second):
		t.Fatal("dialog did not close")
		return "", nil
	}
}

func press(dlg windows.HWND, id uintptr) { procPostMessage.Call(uintptr(dlg), wmCommand, id, 0) }

func samePath(a, b string) bool {
	clean := func(p string) string {
		if long, err := filepath.EvalSymlinks(p); err == nil {
			p = long
		}
		return strings.ToLower(filepath.Clean(p))
	}
	return clean(a) == clean(b)
}

func TestPickFile(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, "logo.png")
	if err := os.WriteFile(want, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := drive(t, func(dlg windows.HWND) bool {
		if !typeName(dlg, want) {
			return false
		}
		press(dlg, idOK)
		return true
	}, func() (string, error) {
		return PickFile(Options{Title: "wintp test", Folder: dir,
			Filters: []Filter{{"Images", "*.png;*.ico"}, {"All files", "*.*"}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(got, want) {
		t.Fatalf("PickFile = %q, want %q", got, want)
	}
}

func TestPickFolder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Photos")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// "Select Folder" with nothing typed picks the folder being shown.
	got, err := drive(t, func(dlg windows.HWND) bool {
		press(dlg, idOK)
		return true
	}, func() (string, error) {
		return PickFolder(Options{Title: "wintp test", Folder: sub})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(got, sub) {
		t.Fatalf("PickFolder = %q, want %q", got, sub)
	}
}

func TestCancel(t *testing.T) {
	_, err := drive(t, func(dlg windows.HWND) bool {
		press(dlg, idCancel)
		return true
	}, func() (string, error) {
		return PickFolder(Options{Title: "wintp test", Folder: t.TempDir()})
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("err = %v, want ErrCancelled", err)
	}
}
