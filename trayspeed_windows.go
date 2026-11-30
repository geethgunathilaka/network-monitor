//go:build windows

package main

// The second tray icon, with the live download and upload speed. The tray library
// draws only one icon, so this one is managed directly.

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"network-monitor/internal/trayicon"
)

var (
	shell32                   = windows.NewLazySystemDLL("shell32.dll")
	pShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	pCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	pDestroyIcon              = user32.NewProc("DestroyIcon")
	pGetSystemMetricsForDpi   = user32.NewProc("GetSystemMetricsForDpi")
	pRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
)

const (
	nimAdd, nimModify, nimDelete = 0, 1, 2
	nifMessage, nifIcon, nifTip  = 1, 2, 4
	smCxSmIcon                   = 49
	wmTrayCallback               = 0x8001 // WM_APP + 1
	wmLButtonUp                  = 0x0202
	wmRButtonUp                  = 0x0205
	speedIconID                  = 7
)

// notifyIconData mirrors NOTIFYICONDATAW.
type notifyIconData struct {
	Size            uint32
	Hwnd            uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            windows.GUID
	BalloonIcon     uintptr
}

type speedIcon struct {
	mu      sync.Mutex
	window  uintptr // receives the icon's clicks
	shown   bool
	gone    bool // the program is quitting
	picture string
	tip     string
	icon    uintptr
	// taskbarCreated is the message Windows sends when the taskbar restarts
	taskbarCreated uintptr
	onClick        func()
}

func (t *speedIcon) init(window uintptr) {
	t.window = window
	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	t.taskbarCreated, _, _ = pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
}

// handle deals with the window messages of the icon.
func (t *speedIcon) handle(msg, lp uintptr) {
	switch {
	case msg == wmTrayCallback:
		if m := lp & 0xffff; (m == wmLButtonUp || m == wmRButtonUp) && t.onClick != nil {
			go t.onClick()
		}
	case msg == t.taskbarCreated && msg != 0:
		t.mu.Lock()
		t.shown, t.picture = false, "" // add it again at the next update
		t.mu.Unlock()
	}
}

func (t *speedIcon) data() notifyIconData {
	d := notifyIconData{Hwnd: t.window, ID: speedIconID}
	d.Size = uint32(unsafe.Sizeof(d))
	return d
}

// set shows the icon with these speeds.
func (t *speedIcon) set(scale float64, down, up string, offline bool, tip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	picture := down + "|" + up
	if offline {
		picture = "offline"
	}
	if t.gone || t.window == 0 || (t.shown && picture == t.picture && tip == t.tip) {
		return
	}
	size := int(16*scale + 0.5)
	if pGetSystemMetricsForDpi.Find() == nil {
		if v, _, _ := pGetSystemMetricsForDpi.Call(smCxSmIcon, uintptr(96*scale+0.5)); v > 0 {
			size = int(v)
		}
	}
	png := trayicon.Speed(size, down, up, offline)
	icon, _, _ := pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&png[0])), uintptr(len(png)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	if icon == 0 {
		return
	}
	d := t.data()
	d.Flags, d.CallbackMessage, d.Icon = nifMessage|nifIcon|nifTip, wmTrayCallback, icon
	copy(d.Tip[:len(d.Tip)-1], windows.StringToUTF16(tip))
	action := uintptr(nimModify)
	if !t.shown {
		action = nimAdd
	}
	ok, _, _ := pShellNotifyIconW.Call(action, uintptr(unsafe.Pointer(&d)))
	if ok == 0 {
		// the taskbar was not ready, or lost the icon: add it next time
		t.shown = false
		pDestroyIcon.Call(icon)
		return
	}
	if t.icon != 0 {
		pDestroyIcon.Call(t.icon)
	}
	t.icon, t.shown, t.picture, t.tip = icon, true, picture, tip
}

func (t *speedIcon) remove() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.shown {
		return
	}
	d := t.data()
	pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	pDestroyIcon.Call(t.icon)
	t.icon, t.shown, t.picture = 0, false, ""
}

// close removes the icon for good.
func (t *speedIcon) close() {
	t.remove()
	t.mu.Lock()
	t.gone = true
	t.mu.Unlock()
}
