//go:build windows && !songfrogusb

package main

// The UI lives in the notification area. The player and its data always
// stay on the loopback server, including when Explorer restarts.
import (
	"context"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var user32 = windows.NewLazySystemDLL("user32.dll")
var notifyIcon = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")

func win(name string, args ...uintptr) uintptr {
	n, _, _ := user32.NewProc(name).Call(args...)
	return n
}

type winClass struct {
	size, style                   uint32
	proc                          uintptr
	extraClass, extraWindow       int32
	instance, icon, cursor, brush windows.Handle
	menu, name                    *uint16
	small                         windows.Handle
}
type winPoint struct{ x, y int32 }
type winMessage struct {
	window  uintptr
	message uint32
	w, l    uintptr
	tick    uint32
	point   winPoint
	private uint32
}

// NOTIFYICONDATAW through the v1 tooltip. No balloons or global hooks.
type trayIcon struct {
	size                uint32
	window              uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [64]uint16
}

func (icon *trayIcon) send(action uintptr, tip string) bool {
	copy(icon.tip[:], windows.StringToUTF16(tip))
	icon.tip[len(icon.tip)-1] = 0
	ok, _, _ := notifyIcon.Call(action, uintptr(unsafe.Pointer(icon)))
	return ok != 0
}

const (
	trayEvent  = 0x8001
	trayReopen = 0x8002
	trayUpdate = 0x8003
	trayClose  = 0x8004
	winRun     = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"
	winPrefs   = "Software\\FicusFicusov\\SongFrog USB"
)

func winAlert(message string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wstr(message))), uintptr(unsafe.Pointer(wstr("SongFrog USB"))), 0x30)
}

// Only change the current user's startup preference when they choose
// "Open at sign-in". Running the portable app never enables it by default.
func winLogin(change bool) bool {
	name, err := os.Executable()
	if err != nil {
		return false
	}
	launch := "\"" + name + "\" --background"
	const label = "SongFrog USB"
	k, err := registry.OpenKey(registry.CURRENT_USER, winRun, registry.QUERY_VALUE)
	enabled := false
	if err == nil {
		v, _, e := k.GetStringValue(label)
		enabled = e == nil && v == launch
		k.Close()
	}
	if !change {
		return enabled
	}
	k, _, err = registry.CreateKey(registry.CURRENT_USER, winRun, registry.SET_VALUE)
	if err == nil {
		if enabled {
			err = k.DeleteValue(label)
		} else {
			err = k.SetStringValue(label, launch)
		}
		k.Close()
	}
	if err != nil {
		winAlert("Couldn’t change the sign-in setting. You can still start SongFrog USB yourself.")
		return enabled
	}
	return !enabled
}
func winAutomatic(toggle bool) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, winPrefs, registry.QUERY_VALUE)
	auto := true
	if err == nil {
		v, _, _ := k.GetIntegerValue("ManualOpen")
		auto = v != 1
		k.Close()
	}
	if !toggle {
		return auto
	}
	k, _, err = registry.CreateKey(registry.CURRENT_USER, winPrefs, registry.SET_VALUE)
	if err == nil {
		var v uint32
		if auto {
			v = 1
		}
		err = k.SetDWordValue("ManualOpen", v)
		k.Close()
	}
	if err != nil {
		winAlert("Couldn’t save your preference.")
		return auto
	}
	return !auto
}
func showTrayMenu(window uintptr, status string, automatic bool) int {
	menu := win("CreatePopupMenu")
	if menu == 0 {
		return 0
	}
	defer win("DestroyMenu", menu)
	add := func(id int, label string, checked bool) {
		flags := uintptr(0)
		if checked {
			flags |= 8
		}
		if id == 0 {
			flags |= 1
		}
		if label == "" {
			flags = 0x800
		}
		user32.NewProc("AppendMenuW").Call(menu, flags, uintptr(id), uintptr(unsafe.Pointer(wstr(label))))
	}
	add(0, status, false)
	add(0, "", false)
	add(1, "Open SongFrog in Browser", false)
	add(2, "Open Library When HiBy Connects", automatic)
	add(3, "Open at sign-in", winLogin(false))
	add(0, "", false)
	add(4, "Quit SongFrog USB", false)
	var pt winPoint
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
	win("SetForegroundWindow", window)
	id := win("TrackPopupMenu", menu, 0x102, uintptr(pt.x), uintptr(pt.y), 0, window, 0)
	win("PostMessageW", window, 0, 0, 0)
	return int(id)
}
func runDesktop(parent context.Context, quiet bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	windows.SetErrorMode(1) // Don't prompt to insert media into empty readers.
	name := wstr("FicusFicusov.SongFrogUSB")
	lock, e := windows.CreateMutex(nil, false, wstr("Local\\FicusFicusov.SongFrogUSB"))
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if e == windows.ERROR_ALREADY_EXISTS {
		if !quiet {
			for i := 0; i < 30; i++ {
				h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(name)), 0)
				if h != 0 {
					win("PostMessageW", h, trayReopen, 0, 0)
					break
				}
				time.Sleep(60 * time.Millisecond)
			}
		}
		return
	}
	if e != nil {
		winAlert("Couldn’t start SongFrog USB.")
		return
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	m, ln, err := newUSBDesktop("", "")
	if err != nil {
		winAlert("Couldn’t start the local player. Try opening SongFrog USB again.")
		return
	}
	defer ln.Close()
	status := "Waiting for HiBy"
	auto := winAutomatic(false)
	var tray trayIcon
	var gate launchGate
	var instance windows.Handle
	if windows.GetModuleHandleEx(2, nil, &instance) != nil {
		return
	}
	var png, _ = frontend.ReadFile("docs/frog.png")
	if len(png) > 0 {
		tray.icon, _, _ = user32.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&png[0])), uintptr(len(png)), 1, 0x30000, 24, 24, 0)
		if tray.icon != 0 {
			defer win("DestroyIcon", tray.icon)
		}
	}
	if tray.icon == 0 {
		tray.icon = win("LoadIconW", 0, 32579)
	}
	restart, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wstr("TaskbarCreated"))))
	open := func(manual bool) {
		show := int32(4)
		if manual {
			show = 1
			gate.last = time.Now()
			m.rescan()
		}
		if e := windows.ShellExecute(0, wstr("open"), wstr(m.address()), nil, nil, show); e != nil {
			winAlert("Choose a default web browser in Windows Settings, then open SongFrog USB again.")
		}
	}
	type event struct {
		state usbState
		tab   bool
	}
	changes := make(chan event, 32)
	update := func(evt event) {
		state := evt.state
		status = desktopStatus(state)
		tray.send(1, "SongFrog USB · "+status)
		if gate.shouldOpen(state.State, evt.tab, time.Now()) && auto {
			open(false)
		}
	}
	proc := windows.NewCallback(func(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
		if restart != 0 && uintptr(message) == restart {
			tray.send(0, "SongFrog USB · "+status)
			return 0
		}
		switch message {
		case 0x219, 0x218: // device change or wake
			m.rescan()
		case trayUpdate:
			select {
			case evt := <-changes:
				update(evt)
			default:
			}
			return 0
		case trayReopen:
			open(true)
			return 0
		case trayEvent:
			if lparam == 0x202 {
				open(true)
			}
			if lparam == 0x205 {
				switch showTrayMenu(hwnd, status, auto) {
				case 1:
					open(true)
				case 2:
					auto = winAutomatic(true)
				case 3:
					winLogin(true)
				case 4:
					win("PostMessageW", hwnd, trayClose, 0, 0)
				}
			}
			return 0
		case 0x10, trayClose:
			win("DestroyWindow", hwnd)
			return 0
		case 2:
			cancel()
			win("PostQuitMessage", 0)
			return 0
		}
		return win("DefWindowProcW", hwnd, uintptr(message), wparam, lparam)
	})
	cl := winClass{proc: proc, instance: instance, name: name}
	cl.size = uint32(unsafe.Sizeof(cl))
	atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cl)))
	if atom == 0 {
		winAlert("Couldn’t create the SongFrog menu.")
		return
	}
	hwnd, _, _ := user32.NewProc("CreateWindowExW").Call(0, atom, 0, 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		winAlert("Couldn’t create the SongFrog menu.")
		return
	}
	tray.size = uint32(unsafe.Offsetof(tray.tip)) + 128
	tray.window = hwnd
	tray.id = 1
	tray.flags = 7
	tray.callback = trayEvent
	if !tray.send(0, "SongFrog USB · "+status) {
		win("DestroyWindow", hwnd)
		winAlert("Couldn’t add SongFrog USB to the taskbar. Try again.")
		return
	}
	defer tray.send(2, "")
	m.publish = func(s usbState, tab bool) {
		select {
		case changes <- event{s, tab}:
			win("PostMessageW", hwnd, trayUpdate, 0, 0)
		case <-ctx.Done():
		}
	}
	done := make(chan struct{})
	go func() { defer close(done); m.servePortable(ctx, ln); win("PostMessageW", hwnd, trayClose, 0, 0) }()
	if !quiet {
		open(true)
	}
	var msg winMessage
	for {
		n, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(n) <= 0 {
			break
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
	cancel()
	<-done
}
