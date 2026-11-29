//go:build realui

// go test -tags realui -run RealWheel ./internal/ui  (opens a real window briefly)
package ui

import (
	"fmt"
	"os"
	"testing"
	"time"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/sys/windows"
)

var realApp fyne.App

// The GLFW driver must run on the main thread, which TestMain owns.
func TestMain(m *testing.M) {
	realApp = app.New()
	ApplyTheme(realApp)
	code := 0
	go func() {
		time.Sleep(500 * time.Millisecond)
		code = m.Run()
		fyne.Do(realApp.Quit)
	}()
	realApp.Run()
	os.Exit(code)
}

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	postMessage = user32.NewProc("PostMessageW")
	clientToScr = user32.NewProc("ClientToScreen")
)

func lparam(x, y int32) uintptr { return uintptr(uint32(uint16(x)) | uint32(uint16(y))<<16) }

// wheel posts real mouse messages: move to (x,y) in client pixels, then
// notches of wheel-down.
func wheel(hwnd uintptr, x, y int32, notches int) {
	postMessage.Call(hwnd, 0x0200 /*WM_MOUSEMOVE*/, 0, lparam(x, y))
	time.Sleep(100 * time.Millisecond)
	pt := struct{ X, Y int32 }{x, y}
	clientToScr.Call(hwnd, uintptr(unsafePointer(&pt)))
	for i := 0; i < notches; i++ {
		notch := int16(-120)
		delta := uint32(uint16(notch)) << 16
		postMessage.Call(hwnd, 0x020A /*WM_MOUSEWHEEL*/, uintptr(delta), lparam(pt.X, pt.Y))
		time.Sleep(40 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond) // let the glide finish
}

func TestRealWheelOverEntry(t *testing.T) {
	for _, mode := range []string{"plain Fyne scroll", "scrollPage"} {
		var w fyne.Window
		var scroll *container.Scroll
		var entry *widget.Entry
		fyne.DoAndWait(func() {
			col := vbox(10)
			entry = widget.NewEntry()
			entry.SetText("hover here and use the wheel")
			col.Add(widget.NewLabel("top"))
			col.Add(entry)
			for i := 0; i < 60; i++ {
				col.Add(widget.NewLabel(fmt.Sprint("row ", i)))
			}
			var content fyne.CanvasObject
			if mode == "scrollPage" {
				content = scrollPage(col)
				scroll = content.(*fyne.Container).Objects[0].(*container.Scroll)
			} else {
				scroll = container.NewVScroll(col)
				content = scroll
			}
			w = realApp.NewWindow(mode)
			w.SetContent(content)
			w.Resize(fyne.NewSize(420, 320))
			w.Show()
		})
		time.Sleep(700 * time.Millisecond)

		var hwnd uintptr
		var scale float32
		var ex, ey float32
		fyne.DoAndWait(func() {
			w.(driver.NativeWindow).RunNative(func(ctx any) { hwnd = ctx.(driver.WindowsWindowContext).HWND })
			scale = w.Canvas().Scale()
			p := fyne.CurrentApp().Driver().AbsolutePositionForObject(entry)
			ex, ey = p.X+20, p.Y+entry.Size().Height/2
		})
		wheel(hwnd, int32(ex*scale), int32(ey*scale), 3)
		var off float32
		fyne.DoAndWait(func() { off = scroll.Offset.Y })
		fmt.Printf("%-18s 3 wheel notches over a text box -> page moved %.0f px\n", mode, off)
		if mode == "scrollPage" && off < 100 {
			t.Errorf("page did not scroll over the entry (offset %.0f)", off)
		}
		fyne.DoAndWait(w.Close)
	}
}

func unsafePointer(p *struct{ X, Y int32 }) unsafe.Pointer { return unsafe.Pointer(p) }

func TestRealClickAndTypeThroughRelay(t *testing.T) {
	var w fyne.Window
	var entry *widget.Entry
	fyne.DoAndWait(func() {
		entry = widget.NewEntry()
		w = realApp.NewWindow("click test")
		w.SetContent(scrollPage(vbox(10, widget.NewLabel("top"), entry)))
		w.Resize(fyne.NewSize(420, 200))
		w.Show()
	})
	time.Sleep(700 * time.Millisecond)
	var hwnd uintptr
	var x, y int32
	fyne.DoAndWait(func() {
		w.(driver.NativeWindow).RunNative(func(ctx any) { hwnd = ctx.(driver.WindowsWindowContext).HWND })
		s := w.Canvas().Scale()
		p := fyne.CurrentApp().Driver().AbsolutePositionForObject(entry)
		x, y = int32((p.X+20)*s), int32((p.Y+entry.Size().Height/2)*s)
	})
	postMessage.Call(hwnd, 0x0200, 0, lparam(x, y))
	time.Sleep(100 * time.Millisecond)
	postMessage.Call(hwnd, 0x0201 /*WM_LBUTTONDOWN*/, 1, lparam(x, y))
	postMessage.Call(hwnd, 0x0202 /*WM_LBUTTONUP*/, 0, lparam(x, y))
	time.Sleep(300 * time.Millisecond)
	for _, r := range "hi" {
		postMessage.Call(hwnd, 0x0102 /*WM_CHAR*/, uintptr(r), 0)
	}
	time.Sleep(300 * time.Millisecond)
	var focused bool
	var text string
	fyne.DoAndWait(func() { focused = w.Canvas().Focused() == entry; text = entry.Text })
	fmt.Printf("click focuses the text box: %v; typed text: %q\n", focused, text)
	if !focused || text != "hi" {
		t.Error("the wheel relay blocks clicking or typing")
	}
	fyne.DoAndWait(w.Close)
}
