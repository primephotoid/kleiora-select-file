package main

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	modKernel32           = syscall.NewLazyDLL("kernel32.dll")
	modGdi32              = syscall.NewLazyDLL("gdi32.dll")
	procRegisterClassExW  = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW   = modUser32.NewProc("CreateWindowExW")
	procShowWindow        = modUser32.NewProc("ShowWindow")
	procUpdateWindow      = modUser32.NewProc("UpdateWindow")
	procDestroyWindow     = modUser32.NewProc("DestroyWindow")
	procPostMessageW      = modUser32.NewProc("PostMessageW")
	procPostQuitMessage   = modUser32.NewProc("PostQuitMessage")
	procGetMessageW       = modUser32.NewProc("GetMessageW")
	procTranslateMessage  = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW  = modUser32.NewProc("DispatchMessageW")
	procDefWindowProcW    = modUser32.NewProc("DefWindowProcW")
	procBeginPaint        = modUser32.NewProc("BeginPaint")
	procEndPaint          = modUser32.NewProc("EndPaint")
	procFillRect          = modUser32.NewProc("FillRect")
	procDrawTextW         = modUser32.NewProc("DrawTextW")
	procInvalidateRect    = modUser32.NewProc("InvalidateRect")
	procSetTimer          = modUser32.NewProc("SetTimer")
	procKillTimer         = modUser32.NewProc("KillTimer")
	procGetModuleHandleW  = modKernel32.NewProc("GetModuleHandleW")
	procCreateSolidBrush  = modGdi32.NewProc("CreateSolidBrush")
	procDeleteObject      = modGdi32.NewProc("DeleteObject")
	procCreateFontW       = modGdi32.NewProc("CreateFontW")
	procSelectObject      = modGdi32.NewProc("SelectObject")
	procSetBkMode         = modGdi32.NewProc("SetBkMode")
	procSetTextColor      = modGdi32.NewProc("SetTextColor")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type rectWin struct {
	left, top, right, bottom int32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rectWin
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type msgWin struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

var (
	splashMu   sync.Mutex
	splashHwnd uintptr
	splashTick int32
)

func showNativeSplash() {
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("KleioraFlowSplashClass")
		titlePtr, _ := syscall.UTF16PtrFromString("Kleiora Flow")

		bgBrush, _, _ := procCreateSolidBrush.Call(0x001A1716)     // BGR for #16171A
		goldBrush, _, _ := procCreateSolidBrush.Call(0x00F0985C)   // BGR for #5C98F0 (Studio Blue)
		trackBrush, _, _ := procCreateSolidBrush.Call(0x00332C2A)  // BGR for #2A2C33
		borderBrush, _, _ := procCreateSolidBrush.Call(0x003A3431) // BGR for #31343A

		titleFont, _, _ := procCreateFontW.Call(30, 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Segoe UI"))))
		subFont, _, _ := procCreateFontW.Call(15, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Segoe UI"))))
		statusFont, _, _ := procCreateFontW.Call(13, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Segoe UI"))))

		defer func() {
			procDeleteObject.Call(bgBrush)
			procDeleteObject.Call(goldBrush)
			procDeleteObject.Call(trackBrush)
			procDeleteObject.Call(borderBrush)
			procDeleteObject.Call(titleFont)
			procDeleteObject.Call(subFont)
			procDeleteObject.Call(statusFont)
		}()

		const (
			splashW = 460
			splashH = 220
			wmPaint = 0x000F
			wmTimer = 0x0113
			wmClose = 0x0010
			wmDestroy = 0x0002
		)

		wndProc := syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
			switch msg {
			case wmTimer:
				splashTick = (splashTick + 1) % 40
				procInvalidateRect.Call(hwnd, 0, 0)
				return 0
			case wmPaint:
				var ps paintStruct
				hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
				rcFull := rectWin{0, 0, splashW, splashH}
				procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcFull)), borderBrush)
				rcInner := rectWin{1, 1, splashW - 1, splashH - 1}
				procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcInner)), bgBrush)
				rcTop := rectWin{1, 1, splashW - 1, 4}
				procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcTop)), goldBrush)

				procSetBkMode.Call(hdc, 1) // TRANSPARENT

				// Title
				procSelectObject.Call(hdc, titleFont)
				procSetTextColor.Call(hdc, 0x00F5F5F5)
				rcTitle := rectWin{28, 44, splashW - 28, 86}
				t1, _ := syscall.UTF16PtrFromString("KLEIORA FLOW")
				procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(t1)), ^uintptr(0), uintptr(unsafe.Pointer(&rcTitle)), 0x00000001)

				// Subtitle
				procSelectObject.Call(hdc, subFont)
				procSetTextColor.Call(hdc, 0x00F0985C)
				rcSub := rectWin{28, 88, splashW - 28, 114}
				t2, _ := syscall.UTF16PtrFromString("Album Studio  ·  Print Ready 300 DPI")
				procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(t2)), ^uintptr(0), uintptr(unsafe.Pointer(&rcSub)), 0x00000001)

				// Progress track & animated bar
				rcTrack := rectWin{48, 148, splashW - 48, 154}
				procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcTrack)), trackBrush)
				barW := int32(110)
				trackSpan := int32(splashW - 96 - barW)
				pos := (splashTick * trackSpan) / 39
				rcBar := rectWin{48 + pos, 148, 48 + pos + barW, 154}
				procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcBar)), goldBrush)

				// Status
				procSelectObject.Call(hdc, statusFont)
				procSetTextColor.Call(hdc, 0x009E9E9E)
				rcStat := rectWin{28, 168, splashW - 28, 192}
				t3, _ := syscall.UTF16PtrFromString("Memuat modul & workspace...")
				procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(t3)), ^uintptr(0), uintptr(unsafe.Pointer(&rcStat)), 0x00000001)

				procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
				return 0
			case wmClose:
				procKillTimer.Call(hwnd, 1)
				procDestroyWindow.Call(hwnd)
				return 0
			case wmDestroy:
				procPostQuitMessage.Call(0)
				return 0
			}
			ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
			return ret
		})

		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   wndProc,
			hInstance:     hInst,
			hbrBackground: bgBrush,
			lpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		sw, _, _ := procGetSystemMetrics.Call(0) // SM_CXSCREEN
		sh, _, _ := procGetSystemMetrics.Call(1) // SM_CYSCREEN
		x := (int32(sw) - splashW) / 2
		y := (int32(sh) - splashH) / 2

		const (
			wsPopup   = 0x80000000
			wsVisible = 0x10000000
			wsExTop   = 0x00000008
			wsExTool  = 0x00000080
		)
		hwnd, _, _ := procCreateWindowExW.Call(
			wsExTop|wsExTool,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(titlePtr)),
			wsPopup|wsVisible,
			uintptr(x), uintptr(y), splashW, splashH,
			0, 0, hInst, 0,
		)

		splashMu.Lock()
		splashHwnd = hwnd
		splashMu.Unlock()
		close(ready)

		if hwnd == 0 {
			return
		}
		procShowWindow.Call(hwnd, 5)
		procUpdateWindow.Call(hwnd)
		procSetTimer.Call(hwnd, 1, 35, 0)

		var m msgWin
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}

		splashMu.Lock()
		splashHwnd = 0
		splashMu.Unlock()
	}()

	<-ready
	// Safety auto-close after 7 seconds
	time.AfterFunc(7*time.Second, closeNativeSplash)
}

func closeNativeSplash() {
	splashMu.Lock()
	hwnd := splashHwnd
	splashMu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, 0x0010, 0, 0) // WM_CLOSE
	}
}
