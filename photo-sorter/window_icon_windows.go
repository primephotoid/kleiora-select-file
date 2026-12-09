package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	procEnumWindows       = modUser32.NewProc("EnumWindows")
	procGetWindowTextW    = modUser32.NewProc("GetWindowTextW")
	procIsWindowVisible   = modUser32.NewProc("IsWindowVisible")
	procLoadImageW        = modUser32.NewProc("LoadImageW")
	procSendMessageW      = modUser32.NewProc("SendMessageW")
	procGetSystemMetrics  = modUser32.NewProc("GetSystemMetrics")
)

const (
	wmSetIcon      = 0x0080
	iconSmall      = 0
	iconBig        = 1
	imageIcon      = 1
	lrLoadFromFile = 0x0010
	smCxIcon       = 11
	smCyIcon       = 12
	smCxSmIcon     = 49
	smCySmIcon     = 50
)

func resolveIconPath() string {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "icon.ico")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	// Fallback: write embedded icon.ico to temp directory
	tmp := filepath.Join(os.TempDir(), "kleiora-select-icon.ico")
	_ = os.WriteFile(tmp, iconICO, 0o644)
	return tmp
}

func applyNativeWindowIcon(windowTitle string) bool {
	icoPath := resolveIconPath()
	icoPtr, err := syscall.UTF16PtrFromString(icoPath)
	if err != nil {
		return false
	}

	cxBig, _, _ := procGetSystemMetrics.Call(smCxIcon)
	cyBig, _, _ := procGetSystemMetrics.Call(smCyIcon)
	if cxBig < 48 {
		cxBig = 48
		cyBig = 48
	}
	cxSmall, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cySmall, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	if cxSmall < 24 {
		cxSmall = 24
		cySmall = 24
	}

	hIconBig, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(icoPtr)), imageIcon, cxBig, cyBig, lrLoadFromFile)
	hIconSmall, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(icoPtr)), imageIcon, cxSmall, cySmall, lrLoadFromFile)
	if hIconBig == 0 && hIconSmall == 0 {
		return false
	}

	applied := false
	target := strings.ToLower(strings.TrimSpace(windowTitle))

	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		buf := make([]uint16, 256)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 {
			return 1
		}
		title := strings.ToLower(syscall.UTF16ToString(buf[:n]))
		if title == target || strings.HasPrefix(title, target+" ") || strings.HasPrefix(title, target+"-") {
			if hIconBig != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIconBig)
			}
			if hIconSmall != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIconSmall)
			}
			applied = true
		}
		return 1
	})

	_, _, _ = procEnumWindows.Call(cb, 0)
	return applied
}

// enforceCrispTaskbarIcon polls briefly after window launch and re-applies native HD HICON
// so Chromium's 16x16 favicon overwrite cannot blur the Windows taskbar icon.
func enforceCrispTaskbarIcon() {
	go func() {
		for i := 0; i < 16; i++ {
			time.Sleep(250 * time.Millisecond)
			applyNativeWindowIcon("Kleiora Select")
		}
	}()
}
