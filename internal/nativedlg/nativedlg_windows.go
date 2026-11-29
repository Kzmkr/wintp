// Package nativedlg shows the Windows file and folder pickers (the
// IFileOpenDialog that Explorer and other Windows apps use), so wintp's
// drives appear with their icons, thumbnails, Quick Access and the rest of
// the shell around them.
package nativedlg

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ErrCancelled is returned when the user closes the dialog without choosing.
var ErrCancelled = errors.New("cancelled")

// Filter is one entry of the file type list, e.g. {"Images", "*.png;*.jpg"}.
type Filter struct {
	Name, Pattern string
}

// Options configures a dialog. Owner is the parent window's HWND (0 for
// none); the parent is disabled while the dialog is open.
type Options struct {
	Owner   uintptr
	Title   string
	Folder  string // initial folder; empty lets Windows choose (last used)
	Filters []Filter
}

var (
	ole32   = windows.NewLazySystemDLL("ole32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procCoInitializeEx              = ole32.NewProc("CoInitializeEx")
	procCoUninitialize              = ole32.NewProc("CoUninitialize")
	procCoCreateInstance            = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree               = ole32.NewProc("CoTaskMemFree")
	procSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")

	clsidFileOpenDialog = windows.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde,
		Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iidFileOpenDialog = windows.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768,
		Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	iidShellItem = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee,
		Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

const (
	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
	clsctxInprocServer      = 0x1

	fosNoChangeDir      = 0x8
	fosPickFolders      = 0x20
	fosForceFileSystem  = 0x40
	fosPathMustExist    = 0x800
	fosFileMustExist    = 0x1000
	sigdnFileSysPath    = 0x80058000
	hresultCancelled    = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)
	vtblRelease         = 2
	vtblShow            = 3
	vtblSetFileTypes    = 4
	vtblSetOptions      = 9
	vtblGetOptions      = 10
	vtblSetFolder       = 12
	vtblSetTitle        = 17
	vtblGetResult       = 20
	vtblItemDisplayName = 5
)

// comObject is any COM interface pointer: its first field is the vtable.
type comObject struct{ vtbl *[32]uintptr }

func (o *comObject) call(method int, args ...uintptr) uintptr {
	hr, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hr
}

func (o *comObject) release() { o.call(vtblRelease) }

func failed(hr uintptr) bool { return int32(hr) < 0 }

// PickFolder shows the folder picker and returns the chosen folder.
func PickFolder(o Options) (string, error) { return show(o, fosPickFolders) }

// PickFile shows the open-file picker and returns the chosen file.
func PickFile(o Options) (string, error) { return show(o, fosFileMustExist) }

// show runs the dialog on its own COM thread and blocks until it closes.
// Call it from a goroutine: the caller's UI thread must keep running.
func show(o Options, extra uint32) (string, error) {
	type result struct {
		path string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
		if failed(hr) {
			ch <- result{err: fmt.Errorf("CoInitializeEx: 0x%08x", uint32(hr))}
			return
		}
		defer procCoUninitialize.Call()
		p, err := run(o, extra)
		ch <- result{p, err}
	}()
	r := <-ch
	return r.path, r.err
}

func run(o Options, extra uint32) (string, error) {
	var dlg *comObject
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0,
		clsctxInprocServer, uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if failed(hr) || dlg == nil {
		return "", fmt.Errorf("create file dialog: 0x%08x", uint32(hr))
	}
	defer dlg.release()

	var opts uint32
	dlg.call(vtblGetOptions, uintptr(unsafe.Pointer(&opts)))
	opts |= extra | fosForceFileSystem | fosPathMustExist | fosNoChangeDir
	if hr := dlg.call(vtblSetOptions, uintptr(opts)); failed(hr) {
		return "", fmt.Errorf("set dialog options: 0x%08x", uint32(hr))
	}
	if o.Title != "" {
		dlg.call(vtblSetTitle, uintptr(unsafe.Pointer(utf16(o.Title))))
	}
	if len(o.Filters) > 0 {
		type filterSpec struct{ name, spec *uint16 }
		specs := make([]filterSpec, len(o.Filters))
		for i, f := range o.Filters {
			specs[i] = filterSpec{utf16(f.Name), utf16(f.Pattern)}
		}
		dlg.call(vtblSetFileTypes, uintptr(len(specs)), uintptr(unsafe.Pointer(&specs[0])))
		runtime.KeepAlive(specs)
	}
	if o.Folder != "" {
		if item, err := shellItem(o.Folder); err == nil {
			dlg.call(vtblSetFolder, uintptr(unsafe.Pointer(item)))
			item.release()
		}
	}

	hr = dlg.call(vtblShow, o.Owner)
	if uint32(hr) == hresultCancelled {
		return "", ErrCancelled
	}
	if failed(hr) {
		return "", fmt.Errorf("show dialog: 0x%08x", uint32(hr))
	}

	var item *comObject
	if hr := dlg.call(vtblGetResult, uintptr(unsafe.Pointer(&item))); failed(hr) || item == nil {
		return "", fmt.Errorf("dialog result: 0x%08x", uint32(hr))
	}
	defer item.release()
	var name *uint16
	if hr := item.call(vtblItemDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); failed(hr) || name == nil {
		return "", fmt.Errorf("chosen item has no file system path: 0x%08x", uint32(hr))
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(name)))
	return windows.UTF16PtrToString(name), nil
}

func shellItem(path string) (*comObject, error) {
	var item *comObject
	hr, _, _ := procSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(utf16(path))), 0,
		uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
	if failed(hr) || item == nil {
		return nil, fmt.Errorf("open %s: 0x%08x", path, uint32(hr))
	}
	return item, nil
}

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}
