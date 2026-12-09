package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidFileOpenDialog = guid{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = guid{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidIShellItem       = guid{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}

	modOle32   = syscall.NewLazyDLL("ole32.dll")
	modShell32 = syscall.NewLazyDLL("shell32.dll")
	modUser32  = syscall.NewLazyDLL("user32.dll")

	procCoInitializeEx             = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize             = modOle32.NewProc("CoUninitialize")
	procCoCreateInstance           = modOle32.NewProc("CoCreateInstance")
	procCoTaskMemFree              = modOle32.NewProc("CoTaskMemFree")
	procSHCreateItemFromParsingNam = modShell32.NewProc("SHCreateItemFromParsingName")
	procGetForegroundWindow        = modUser32.NewProc("GetForegroundWindow")
)

const (
	coinitApartmentThreaded = 0x2
	clsctxInprocServer      = 0x1
	fosPickFolders          = 0x00000020
	fosForceFileSystem      = 0x00000040
	fosPathMustExist        = 0x00000800
	sigdnFileSysPath        = 0x80058000
	hrCancelled             = 0x800704C7
)

type comObject struct {
	vtbl *uintptr
}

func (o *comObject) vtblEntry(index uintptr) uintptr {
	return *(*uintptr)(unsafe.Pointer(uintptr(unsafe.Pointer(o.vtbl)) + index*unsafe.Sizeof(uintptr(0))))
}

func (o *comObject) release() {
	if o == nil {
		return
	}
	_, _, _ = syscall.SyscallN(o.vtblEntry(2), uintptr(unsafe.Pointer(o)))
}

// pickFolderWindows opens the modern Windows Explorer folder picker (IFileOpenDialog with FOS_PICKFOLDERS).
func pickFolderWindows(initialDir, title string) (string, error) {
	type result struct {
		path string
		err  error
	}
	ch := make(chan result, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
		// S_OK (0) or S_FALSE (1) both require CoUninitialize
		if hr == 0 || hr == 1 {
			defer procCoUninitialize.Call()
		}

		var dialog *comObject
		hr, _, _ = procCoCreateInstance.Call(
			uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
			0,
			clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
			uintptr(unsafe.Pointer(&dialog)),
		)
		if int32(hr) < 0 || dialog == nil {
			ch <- result{err: fmt.Errorf("gagal membuat dialog folder (0x%x)", uint32(hr))}
			return
		}
		defer dialog.release()

		// GetOptions (vtable index 10)
		var opts uint32
		_, _, _ = syscall.SyscallN(dialog.vtblEntry(10), uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(&opts)))

		// SetOptions (vtable index 9)
		opts |= fosPickFolders | fosForceFileSystem | fosPathMustExist
		_, _, _ = syscall.SyscallN(dialog.vtblEntry(9), uintptr(unsafe.Pointer(dialog)), uintptr(opts))

		// SetTitle (vtable index 17)
		dialogTitle := strings.TrimSpace(title)
		if dialogTitle == "" {
			dialogTitle = "Pilih Folder"
		}
		if titlePtr, err := syscall.UTF16PtrFromString(dialogTitle); err == nil {
			_, _, _ = syscall.SyscallN(dialog.vtblEntry(17), uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(titlePtr)))
		}

		// SetOkButtonLabel (vtable index 18)
		if okPtr, err := syscall.UTF16PtrFromString("Pilih Folder"); err == nil {
			_, _, _ = syscall.SyscallN(dialog.vtblEntry(18), uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(okPtr)))
		}

		// SetFolder (vtable index 12) if initialDir exists
		initPath := strings.TrimSpace(initialDir)
		if initPath != "" {
			if fi, err := os.Stat(initPath); err == nil && fi.IsDir() {
				if pathPtr, err := syscall.UTF16PtrFromString(initPath); err == nil {
					var folderItem *comObject
					hrItem, _, _ := procSHCreateItemFromParsingNam.Call(
						uintptr(unsafe.Pointer(pathPtr)),
						0,
						uintptr(unsafe.Pointer(&iidIShellItem)),
						uintptr(unsafe.Pointer(&folderItem)),
					)
					if int32(hrItem) >= 0 && folderItem != nil {
						_, _, _ = syscall.SyscallN(dialog.vtblEntry(12), uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(folderItem)))
						folderItem.release()
					}
				}
			}
		}

		// Show (vtable index 3)
		hwnd, _, _ := procGetForegroundWindow.Call()
		hr, _, _ = syscall.SyscallN(dialog.vtblEntry(3), uintptr(unsafe.Pointer(dialog)), hwnd)
		if uint32(hr) == hrCancelled {
			ch <- result{path: "", err: nil}
			return
		}
		if int32(hr) < 0 {
			ch <- result{err: fmt.Errorf("dialog folder dibatalkan/error (0x%x)", uint32(hr))}
			return
		}

		// GetResult (vtable index 20)
		var item *comObject
		hr, _, _ = syscall.SyscallN(dialog.vtblEntry(20), uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(&item)))
		if int32(hr) < 0 || item == nil {
			ch <- result{err: fmt.Errorf("gagal mengambil folder terpilih")}
			return
		}
		defer item.release()

		// IShellItem::GetDisplayName (vtable index 5)
		var pszName *uint16
		hr, _, _ = syscall.SyscallN(item.vtblEntry(5), uintptr(unsafe.Pointer(item)), sigdnFileSysPath, uintptr(unsafe.Pointer(&pszName)))
		if int32(hr) < 0 || pszName == nil {
			ch <- result{err: fmt.Errorf("gagal membaca path folder")}
			return
		}
		defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pszName)))

		ch <- result{path: utf16PtrToString(pszName), err: nil}
	}()

	res := <-ch
	return res.path, res.err
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var chars []uint16
	for ptr := uintptr(unsafe.Pointer(p)); ; ptr += 2 {
		c := *(*uint16)(unsafe.Pointer(ptr))
		if c == 0 {
			break
		}
		chars = append(chars, c)
	}
	return syscall.UTF16ToString(chars)
}
