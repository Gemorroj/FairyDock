package dock

import (
	"github.com/myparsleycat/fairy"

	"github.com/Gemorroj/FairyDock/internal/win32"
)

// window — методы окна fairy, которые использует док. Интерфейс нужен,
// чтобы проверять логику дока с поддельным окном в тестах.
type window interface {
	HWND() uintptr
	Scale() float32
	Tick(key string, f func(dt float32) bool)
	PostQuiet(f func())
	Update()
	Show()
	Hide()
	SetColors(dark bool, background, text fairy.Color)
	PopupMenu(x, y float32, items []fairy.MenuItem) error
}

// platform — платформенные операции, которые док делает в обход fairy.
type platform interface {
	WorkArea() (win32.Rect, error)
	CursorPos() (x, y int, ok bool)
	SetClientRect(hwnd uintptr, x, y, w, h int) error
	ShowNoActivate(hwnd uintptr)
	ShowTopmostNoActivate(hwnd uintptr)
	UpdateWindow(hwnd uintptr)
	FlushDwm()
	ShellOpen(path string) error
	SetAutostart(enabled bool, exePath string) error
	InfoBox(owner uintptr, title, text string)
	ForegroundWindow() uintptr
	SetForegroundWindow(hwnd uintptr) bool
	TrimWorkingSet()
}

// win32Platform — настоящая реализация platform поверх Win32.
type win32Platform struct{}

func (win32Platform) WorkArea() (win32.Rect, error) { return win32.WorkArea() }

func (win32Platform) CursorPos() (x, y int, ok bool) { return win32.CursorPos() }

func (win32Platform) SetClientRect(hwnd uintptr, x, y, w, h int) error {
	return win32.SetClientRect(hwnd, x, y, w, h)
}

func (win32Platform) ShowNoActivate(hwnd uintptr) { win32.ShowNoActivate(hwnd) }

func (win32Platform) ShowTopmostNoActivate(hwnd uintptr) {
	win32.ShowTopmostNoActivate(hwnd)
}

func (win32Platform) UpdateWindow(hwnd uintptr) { win32.UpdateWindow(hwnd) }

func (win32Platform) FlushDwm() { win32.DwmFlush() }

func (win32Platform) ShellOpen(path string) error { return win32.ShellOpen(path) }

func (win32Platform) SetAutostart(enabled bool, exePath string) error {
	return win32.SetAutostart(enabled, exePath)
}

func (win32Platform) InfoBox(owner uintptr, title, text string) {
	win32.InfoBox(owner, title, text)
}

func (win32Platform) ForegroundWindow() uintptr { return win32.ForegroundWindow() }

func (win32Platform) SetForegroundWindow(hwnd uintptr) bool {
	return win32.SetForegroundWindow(hwnd)
}

func (win32Platform) TrimWorkingSet() { win32.TrimWorkingSet() }
