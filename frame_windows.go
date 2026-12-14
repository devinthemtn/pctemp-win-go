package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	getWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	setWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	setWindowPos     = user32.NewProc("SetWindowPos")
)

const (
	gwlStyle        = ^uintptr(15) // GWL_STYLE (-16)
	wsPopup         = 0x80000000
	wsCaption       = 0x00C00000
	wsSysMenu       = 0x00080000
	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
)

// trimFrame turns Wails' frameless window into a plain popup, like the Rust
// version's. Wails keeps WS_CAPTION on frameless windows, and Windows won't
// let a captioned window be shorter than about 37 px, taller than the 26 px row.
func trimFrame(w *application.WebviewWindow) {
	hwnd := uintptr(w.NativeWindow())
	if hwnd == 0 {
		return
	}
	application.InvokeSync(func() {
		style, _, _ := getWindowLongPtr.Call(hwnd, gwlStyle)
		style = style&^(wsCaption|wsSysMenu) | wsPopup
		setWindowLongPtr.Call(hwnd, gwlStyle, style)
		setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	})
}
