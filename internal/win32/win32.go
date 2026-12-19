//go:build windows

// Package win32 — минимальные обёртки над Win32 API, которых нет в fairy:
// стиль и позиционирование окна дока, курсор, рабочая область экрана,
// запуск файлов, системные сообщения.
package win32

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	autostartKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	autostartName = "FairyDock"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procSetLastError        = kernel32.NewProc("SetLastError")
	procEmptyWorkingSet     = kernel32.NewProc("K32EmptyWorkingSet")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procGetWindowLongPtr    = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procMonitorFromPoint    = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procUpdateWindow        = user32.NewProc("UpdateWindow")
	procMessageBox          = user32.NewProc("MessageBoxW")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procDwmFlush            = dwmapi.NewProc("DwmFlush")
)

// Индексы GetWindowLongPtrW: отрицательные константы как uintptr.
var (
	gwlStyle   = ^uintptr(15) // GWL_STYLE = -16
	gwlExStyle = ^uintptr(19) // GWL_EXSTYLE = -20
)

const (
	wsPopup       = 0x80000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsThickFrame  = 0x00040000
	wsMinimizeBox = 0x00020000
	wsMaximizeBox = 0x00010000

	wsExAppWindow  = 0x00040000
	wsExToolWindow = 0x00000080
	wsExNoActivate = 0x08000000

	swShowNoActivate = 4

	swpNoMove       = 0x0002
	swpNoSize       = 0x0001
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040

	// hwndTopmost — псевдоним HWND_TOPMOST (-1).
	hwndTopmost = ^uintptr(0)

	monitorDefaultToPrimary = 1
)

type monitorInfo struct {
	cbSize    uint32
	rcMonitor windows.Rect
	rcWork    windows.Rect
	dwFlags   uint32
}

// Rect — прямоугольник в физических пикселях экрана.
type Rect struct {
	Left, Top, Right, Bottom int
}

// Width возвращает ширину прямоугольника в пикселях.
func (r Rect) Width() int { return r.Right - r.Left }

// Height возвращает высоту прямоугольника в пикселях.
func (r Rect) Height() int { return r.Bottom - r.Top }

// WorkArea возвращает рабочую область первичного монитора — экран без панели
// задач и других закреплённых панелей — в физических пикселях.
func WorkArea() (Rect, error) {
	// Точка (0, 0) виртуального экрана всегда принадлежит первичному монитору.
	hmon, _, err := procMonitorFromPoint.Call(0, monitorDefaultToPrimary)
	if hmon == 0 {
		return Rect{}, fmt.Errorf("win32: MonitorFromPoint: %w", err)
	}
	var mi monitorInfo
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	if ok, _, err := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return Rect{}, fmt.Errorf("win32: GetMonitorInfoW: %w", err)
	}
	return Rect{
		Left:   int(mi.rcWork.Left),
		Top:    int(mi.rcWork.Top),
		Right:  int(mi.rcWork.Right),
		Bottom: int(mi.rcWork.Bottom),
	}, nil
}

// CursorPos возвращает позицию курсора в физических пикселях экрана.
func CursorPos() (x, y int, ok bool) {
	var p struct{ X, Y int32 }
	r1, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	if r1 == 0 {
		return 0, 0, false
	}
	return int(p.X), int(p.Y), true
}

// callLastError вызывает Win32-функцию с предварительным сбросом последней
// ошибки и возвращает её код, только если он ненулевой: для
// Get/SetWindowLongPtr нулевой результат не всегда означает ошибку.
func callLastError(proc *windows.LazyProc, args ...uintptr) (uintptr, error) {
	procSetLastError.Call(0)
	r1, _, err := proc.Call(args...)
	if err == nil || err == syscall.Errno(0) {
		return r1, nil
	}
	return r1, err
}

// DockWindowStyle превращает окно fairy в панель дока: WS_EX_TOOLWINDOW (без
// панели задач и Alt+Tab), WS_EX_NOACTIVATE (клики не забирают фокус), поверх
// всех окон (HWND_TOPMOST). Стиль окна меняется на WS_POPUP без заголовка и
// рамки: иначе DWM рисует у прозрачного окна свою рамку и кнопку закрытия,
// которые видны сквозь прозрачные участки. Вызывать до первого показа окна.
func DockWindowStyle(hwnd uintptr) error {
	if hwnd == 0 {
		return errors.New("win32: нулевой HWND")
	}
	ex, err := callLastError(procGetWindowLongPtr, hwnd, gwlExStyle)
	if ex == 0 && err != nil {
		return fmt.Errorf("win32: GetWindowLongPtr(GWL_EXSTYLE): %w", err)
	}
	style, err := callLastError(procGetWindowLongPtr, hwnd, gwlStyle)
	if style == 0 && err != nil {
		return fmt.Errorf("win32: GetWindowLongPtr(GWL_STYLE): %w", err)
	}
	newEx := (ex &^ wsExAppWindow) | wsExToolWindow | wsExNoActivate
	newStyle := (style &^ (wsCaption | wsSysMenu | wsThickFrame | wsMinimizeBox | wsMaximizeBox)) | wsPopup
	if prev, err := callLastError(procSetWindowLongPtr, hwnd, gwlExStyle, newEx); prev == 0 && err != nil {
		return fmt.Errorf("win32: SetWindowLongPtr(GWL_EXSTYLE): %w", err)
	}
	if prev, err := callLastError(procSetWindowLongPtr, hwnd, gwlStyle, newStyle); prev == 0 && err != nil {
		return fmt.Errorf("win32: SetWindowLongPtr(GWL_STYLE): %w", err)
	}
	flags := uintptr(swpNoMove | swpNoSize | swpNoActivate | swpFrameChanged)
	if r1, _, err := procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, flags); r1 == 0 {
		return fmt.Errorf("win32: SetWindowPos(HWND_TOPMOST): %w", err)
	}
	return nil
}

// SetClientRect ставит окно (после DockWindowStyle оно WS_POPUP без рамки,
// поэтому окно и клиентская область совпадают) в прямоугольник (x, y, w, h)
// в физических пикселях экрана, оставляя его поверх остальных и не забирая фокус.
func SetClientRect(hwnd uintptr, x, y, w, h int) error {
	if hwnd == 0 {
		return errors.New("win32: нулевой HWND")
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if r1, _, err := procSetWindowPos.Call(hwnd, hwndTopmost,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActivate); r1 == 0 {
		return fmt.Errorf("win32: SetWindowPos: %w", err)
	}
	return nil
}

// ShowNoActivate показывает окно, не забирая фокус у активного приложения.
func ShowNoActivate(hwnd uintptr) {
	procShowWindow.Call(hwnd, swShowNoActivate)
}

// ShowTopmostNoActivate показывает окно поверх всех остальных окон, не
// забирая фокус. Нужно для окна перетаскивания: оно должно быть выше дока.
func ShowTopmostNoActivate(hwnd uintptr) {
	procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
}

// UpdateWindow немедленно перерисовывает окно, не дожидаясь очереди сообщений.
func UpdateWindow(hwnd uintptr) {
	procUpdateWindow.Call(hwnd)
}

// DwmFlush ждёт завершения ближайшей композиции рабочего стола.
func DwmFlush() {
	procDwmFlush.Call()
}

// ShellOpen открывает файл или ярлык так же, как двойной щелчок в проводнике:
// через ShellExecuteW с глаголом "open".
func ShellOpen(path string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("ShellExecute(%q): %w", path, err)
	}
	return nil
}

// SetAutostart включает или выключает запуск программы при входе в Windows
// через ключ HKCU\Software\Microsoft\Windows\CurrentVersion\Run.
func SetAutostart(enabled bool, exePath string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autostartKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("win32: ключ автозагрузки: %w", err)
	}
	defer k.Close()
	if !enabled {
		if err := k.DeleteValue(autostartName); err != nil && err != registry.ErrNotExist {
			return fmt.Errorf("win32: автозагрузка: %w", err)
		}
		return nil
	}
	if exePath == "" {
		return errors.New("win32: пустой путь программы для автозагрузки")
	}
	return k.SetStringValue(autostartName, `"`+exePath+`"`)
}

// TrimWorkingSet выгружает рабочие страницы текущего процесса из физической
// памяти (при следующем обращении они вернутся). Для дока, который почти всё
// время спрятан, это снижает потребление RAM в простое.
func TrimWorkingSet() {
	// -1 — псевдохендл текущего процесса.
	procEmptyWorkingSet.Call(^uintptr(0))
}

// ForegroundWindow возвращает окно на переднем плане (0, если его нет).
func ForegroundWindow() uintptr {
	h, _, _ := procGetForegroundWindow.Call()
	return h
}

// SetForegroundWindow выводит окно на передний план. Возвращает false, если
// Windows не разрешила смену активного окна.
func SetForegroundWindow(hwnd uintptr) bool {
	r, _, _ := procSetForegroundWindow.Call(hwnd)
	return r != 0
}

// ErrorBox показывает системное окно с сообщением об ошибке. Нужно для
// ошибок старта: у GUI-программы может не быть консоли, где их видно.
func ErrorBox(title, text string) {
	messageBox(0, title, text, windows.MB_OK|windows.MB_ICONERROR)
}

// InfoBox показывает системное окно с сообщением; owner — окно-владелец (0 можно).
func InfoBox(owner uintptr, title, text string) {
	messageBox(owner, title, text, windows.MB_OK|windows.MB_ICONINFORMATION)
}

func messageBox(owner uintptr, title, text string, flags uintptr) {
	t, err1 := windows.UTF16PtrFromString(title)
	m, err2 := windows.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return
	}
	procMessageBox.Call(owner, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
}
