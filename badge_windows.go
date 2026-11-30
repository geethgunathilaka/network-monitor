//go:build windows

package main

// The taskbar badge's window: a topmost layered window that sits over the taskbar,
// can be dragged, and opens the apps card when clicked.

import (
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"network-monitor/internal/ui"
)

var (
	pSHQueryUserNotificationState = shell32.NewProc("SHQueryUserNotificationState")
	pFindWindowW                  = user32.NewProc("FindWindowW")
	pFindWindowExW                = user32.NewProc("FindWindowExW")
	pSetWindowTextW               = user32.NewProc("SetWindowTextW")
	pSetWindowLongPtrW            = user32.NewProc("SetWindowLongPtrW")
	pIsWindow                     = user32.NewProc("IsWindow")
)

const (
	smCyScreen  = 1
	smXVirtual  = 76
	smYVirtual  = 77
	smCxVirtual = 78
	smCyVirtual = 79
	// at scale 1, from the left edge: past the weather widget, or at the edge without it
	besideWeather, atLeftEdge = 106, 8
	usageRoom                 = 140 // room kept for the Claude usage that follows
	quietFullScreen           = 2   // QUNS_BUSY, and the two states after it, mean full screen
	quietPresenting           = 4
	gwlpHwndParent            = ^uintptr(7) // -8: for a popup window this sets the owner
	swpNoOwnerZ               = 0x0200
)

type badge struct {
	window  uintptr
	owner   uintptr // the taskbar the window belongs to
	create  func() uintptr
	named   bool
	shown   bool
	moving  bool // being dragged: do not move it back
	x, y    int32
	onMoved func(x, y int)
}

// fullScreen reports a full-screen app or a presentation, which the badge stays off.
func fullScreen() bool {
	if pSHQueryUserNotificationState.Find() != nil {
		return false
	}
	var state int32
	hr, _, _ := pSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&state)))
	return hr == 0 && state >= quietFullScreen && state <= quietPresenting
}

func metric(n uintptr) int32 {
	v, _, _ := pGetSystemMetrics.Call(n)
	return int32(v)
}

// widgetsShown reports whether the weather widget is on the taskbar.
func widgetsShown() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("TaskbarDa")
	return err != nil || v != 0
}

// usageRunning reports whether the Claude usage is on the taskbar too.
func usageRunning() bool {
	class, _ := windows.UTF16PtrFromString("ClaudeUsageMeterOverlay")
	title, _ := windows.UTF16PtrFromString("Claude Usage Taskbar")
	h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
	return h != 0
}

// badgePlace is where the figures go: where the user dragged them, if that is still on
// a screen, otherwise at the left of the taskbar, past the weather widget if shown.
func (o *overlay) badgePlace(savedX, savedY int, w, h int32) (int32, int32) {
	if savedX != -1 || savedY != -1 {
		left, top := metric(smXVirtual), metric(smYVirtual)
		x, y := int32(savedX), int32(savedY)
		// on the taskbar it sits in the middle of the height, whatever its own height
		wa := workArea()
		if height := metric(smCyScreen) - wa.Bottom; height >= h*3/4 && y+h/2 >= wa.Bottom {
			y = wa.Bottom + (height-h)/2
		}
		if x >= left && y >= top && x+w <= left+metric(smCxVirtual) && y+h <= top+metric(smCyVirtual) {
			return x, y
		}
	}
	wa := workArea()
	from := atLeftEdge
	if widgetsShown() {
		from = besideWeather
	}
	x := wa.Left + int32(float64(from)*o.scale)
	if bar := metric(smCyScreen) - wa.Bottom; bar >= h*3/4 {
		return x, wa.Bottom + (bar-h)/2
	}
	return x, wa.Bottom - h - int32(4*o.scale) // no taskbar at the bottom
}

// startLeft is where the Start button begins, or false when that cannot be told.
func startLeft() (int32, bool) {
	class, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	tray, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(class)), 0)
	if tray == 0 {
		return 0, false
	}
	start, _ := windows.UTF16PtrFromString("Start")
	h, _, _ := pFindWindowExW.Call(tray, 0, uintptr(unsafe.Pointer(start)), 0)
	if h == 0 {
		return 0, false
	}
	var r rect
	pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return r.Left, r.Right > r.Left
}

// fitBadge leaves out the provider, then the signal and router, and then everything,
// rather than cover the Start button. It returns nil when nothing fits.
func (o *overlay) fitBadge(b ui.Badge, savedX, savedY int) *image.RGBA {
	x, y := o.badgePlace(savedX, savedY, int32(ui.BadgeSize(b, o.scale)), int32(ui.BadgeHeight*o.scale))
	if y >= workArea().Bottom-int32(8*o.scale) { // on the taskbar
		if left, ok := startLeft(); ok && left > x {
			room := int(left-x) - int(2*o.scale)
			keep := 0
			if savedX == -1 && usageRunning() {
				keep = int(usageRoom * o.scale)
			}
			if ui.BadgeSize(b, o.scale) > room-keep {
				b.Provider = ""
			}
			if ui.BadgeSize(b, o.scale) > room {
				b.Link = nil
			}
			if ui.BadgeSize(b, o.scale) > room {
				return nil
			}
		}
	}
	return ui.RenderBadge(b, o.scale)
}

// attachToTaskbar keeps the window above the taskbar, even while Search or Start lift
// the taskbar over every other window.
func (o *overlay) attachToTaskbar() {
	b := &o.badge
	if ok, _, _ := pIsWindow.Call(b.window); ok == 0 { // the taskbar restarted
		b.window, b.owner, b.shown, b.moving, b.named = b.create(), 0, false, false, false
	}
	class, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	if tray, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(class)), 0); tray != 0 && tray != b.owner {
		pSetWindowLongPtrW.Call(b.window, gwlpHwndParent, tray)
		b.owner = tray
	}
}

// ShowBadge shows the speeds on the taskbar.
func (o *overlay) ShowBadge(content ui.Badge, savedX, savedY int) {
	o.do(func() {
		b := &o.badge
		if b.moving {
			return
		}
		o.attachToTaskbar()
		img := o.fitBadge(content, savedX, savedY)
		if img == nil || fullScreen() {
			o.hideBadgeNow()
			return
		}
		b.x, b.y = o.badgePlace(savedX, savedY, int32(img.Bounds().Dx()), int32(img.Bounds().Dy()))
		present(b.window, img, b.x, b.y)
		if !b.named {
			// the usage meter looks for this title to sit after the speeds
			title, _ := windows.UTF16PtrFromString("Network Speeds Taskbar")
			pSetWindowTextW.Call(b.window, uintptr(unsafe.Pointer(title)))
			b.named = true
		}
		if !b.shown {
			b.shown = true
			pShowWindow.Call(b.window, swShowNoActive)
			o.keepBadgeOnTop()
		}
	})
}

// HideBadge takes the badge off the screen.
func (o *overlay) HideBadge() { o.do(o.hideBadgeNow) }

func (o *overlay) hideBadgeNow() {
	if o.badge.shown && !o.badge.moving {
		pShowWindow.Call(o.badge.window, swHide)
		o.badge.shown = false
	}
}

// keepBadgeOnTop puts the badge back above the taskbar, which raises itself when used.
func (o *overlay) keepBadgeOnTop() {
	if o.badge.shown && !o.badge.moving {
		pSetWindowPos.Call(o.badge.window, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpNoOwnerZ)
	}
}

// badgeMessage handles the mouse on the badge; it reports whether the message is done.
func (o *overlay) badgeMessage(msg uintptr) bool {
	b := &o.badge
	switch msg {
	case wmSetCursor:
		hand, _, _ := pLoadCursorW.Call(0, idcHand)
		pSetCursor.Call(hand)
		return false
	case wmLButtonDown:
		// Windows moves the window while the button is held; if it did not move, that
		// was a click
		pReleaseCapture.Call()
		b.moving = true
		pSendMessageW.Call(b.window, wmNCLButtonDown, htCaption, 0)
		b.moving = false
		var r rect
		pGetWindowRect.Call(b.window, uintptr(unsafe.Pointer(&r)))
		if abs(r.Left-b.x) < 4 && abs(r.Top-b.y) < 4 {
			o.clickApps()
		} else {
			b.x, b.y = r.Left, r.Top
			if b.onMoved != nil {
				b.onMoved(int(r.Left), int(r.Top))
			}
		}
		return true
	}
	return false
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
