package dock

import (
	"errors"
	"fmt"
	"image"
	"testing"

	"github.com/myparsleycat/fairy"

	"github.com/Gemorroj/FairyDock/internal/config"
	"github.com/Gemorroj/FairyDock/internal/win32"
)

// fakeWindow — поддельное окно fairy для проверки логики дока без UI.
type fakeWindow struct {
	hwnd    uintptr
	scale   float32
	tickFn  func(dt float32) bool
	ticking bool
	updates int
	posted  []func()
}

func (w *fakeWindow) HWND() uintptr { return w.hwnd }

func (w *fakeWindow) Scale() float32 {
	if w.scale <= 0 {
		return 1
	}
	return w.scale
}

func (w *fakeWindow) Tick(key string, f func(dt float32) bool) {
	if f == nil {
		w.ticking = false
		w.tickFn = nil
		return
	}
	w.ticking = true
	w.tickFn = f
}

func (w *fakeWindow) PostQuiet(f func()) { w.posted = append(w.posted, f) }

func (w *fakeWindow) Update() { w.updates++ }

func (w *fakeWindow) PopupMenu(x, y float32, items []fairy.MenuItem) error { return nil }

func (w *fakeWindow) runPosted() {
	for len(w.posted) > 0 {
		f := w.posted[0]
		w.posted = w.posted[1:]
		f()
	}
}

// fakePlatform — поддельные Win32-операции с управляемым курсором.
type fakePlatform struct {
	work       win32.Rect
	x, y       int
	cursorOK   bool
	bounds     []bounds
	trims      int
	foreground uintptr
}

func (p *fakePlatform) WorkArea() (win32.Rect, error) { return p.work, nil }

func (p *fakePlatform) CursorPos() (int, int, bool) { return p.x, p.y, p.cursorOK }

func (p *fakePlatform) SetClientRect(hwnd uintptr, x, y, w, h int) error {
	p.bounds = append(p.bounds, bounds{x: x, y: y, w: w, h: h})
	return nil
}

func (p *fakePlatform) ShowNoActivate(hwnd uintptr) {}

func (p *fakePlatform) ShellOpen(path string) error { return nil }

func (p *fakePlatform) InfoBox(owner uintptr, title, text string) {}

func (p *fakePlatform) ForegroundWindow() uintptr { return p.foreground }

func (p *fakePlatform) SetForegroundWindow(hwnd uintptr) bool {
	p.foreground = hwnd
	return true
}

func (p *fakePlatform) TrimWorkingSet() { p.trims++ }

func newTestDock(t *testing.T, n, hideDelayMs int) (*Dock, *fakeWindow, *fakePlatform) {
	t.Helper()
	cfg := config.Default()
	cfg.HideDelayMs = hideDelayMs
	for i := range n {
		cfg.Items = append(cfg.Items, config.Item{Path: fmt.Sprintf(`C:\app%d.exe`, i)})
	}
	w := &fakeWindow{scale: 1}
	p := &fakePlatform{work: win32.Rect{Right: 1000, Bottom: 1000}, cursorOK: true, x: 500, y: 500}
	d := newDock(w, p, func(string) (image.Image, error) { return nil, errors.New("нет значка") }, cfg, "")
	d.scale = 1
	d.work = p.work
	return d, w, p
}

func TestRevealWhileHiding(t *testing.T) {
	d, w, _ := newTestDock(t, 2, 300)

	d.reveal()
	if !d.shown.Load() || d.slideTarget != 1 || !d.ticking.Load() {
		t.Fatalf("reveal скрытого дока: shown=%v target=%v ticking=%v", d.shown.Load(), d.slideTarget, d.ticking.Load())
	}
	if !w.ticking || w.tickFn == nil {
		t.Fatal("reveal не запустил тик окна")
	}

	// Док в процессе скрытия (shown ещё true, но цель уже 0).
	d.slideTarget = 0
	d.slide.Set([4]float32{0.5})
	d.hideTimer = 0.2
	d.reveal()
	if d.slideTarget != 1 {
		t.Errorf("reveal во время скрытия не развернул панель: slideTarget=%v", d.slideTarget)
	}
	if !d.shown.Load() || d.hideTimer != 0 {
		t.Errorf("после reveal во время скрытия: shown=%v hideTimer=%v", d.shown.Load(), d.hideTimer)
	}
	if !d.slide.Moving() {
		t.Error("после reveal панель должна продолжить движение к 1")
	}

	// Повторный reveal уже показанного дока сбрасывает таймер автоскрытия.
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.hideTimer = 0.25
	d.reveal()
	if d.hideTimer != 0 {
		t.Errorf("reveal показанного дока не сбросил hideTimer: %v", d.hideTimer)
	}
}

func TestAutoHideFinishesAndStopsTicker(t *testing.T) {
	d, w, p := newTestDock(t, 2, 0)
	d.reveal()
	// Убираем анимацию выезда: док уже на месте, курсор вне панели.
	d.slide.Set([4]float32{1})
	w.tickFn = d.frameTick
	if !d.ticking.Load() {
		t.Fatal("тик должен быть запущен")
	}
	for i := 0; i < 200 && d.shown.Load(); i++ {
		if !d.frameTick(0.02) {
			// fairy снимает тик, когда frameTick вернул false
			w.ticking = false
			w.tickFn = nil
			break
		}
		w.runPosted()
	}
	w.runPosted()
	if d.shown.Load() {
		t.Fatal("док не спрятался после ухода курсора")
	}
	if d.ticking.Load() || w.ticking {
		t.Error("после скрытия тик должен быть остановлен и снят с окна")
	}
	if d.slideTarget != 0 {
		t.Errorf("slideTarget = %v, хотели 0", d.slideTarget)
	}
	if p.trims == 0 {
		t.Error("после скрытия рабочий набор не выгружался")
	}
}

func TestStepHoverDisablesZoomDuringFileDrag(t *testing.T) {
	d, _, _ := newTestDock(t, 3, 300)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	b := d.desiredBounds()
	d.winX, d.winY, d.winW, d.winH = b.x, b.y, b.w, b.h

	m := d.metrics()
	restTop, _ := restLayout(m)
	d.cursorX = 10
	d.cursorY = restTop + m.pad + 1.5*m.base // центр второй иконки

	d.fileDrag = true
	d.stepHover()
	if d.hoverIdx != -1 {
		t.Errorf("во время перетаскивания файлов hoverIdx = %d, хотели -1", d.hoverIdx)
	}
	for i, s := range d.slots {
		if s.target != m.base {
			t.Errorf("слот %d: target = %v, хотели базовый %v", i, s.target, m.base)
		}
	}

	d.fileDrag = false
	d.stepHover()
	if d.hoverIdx != 1 {
		t.Errorf("без перетаскивания hoverIdx = %d, хотели 1", d.hoverIdx)
	}
	if d.slots[1].target <= m.base {
		t.Errorf("наведённая иконка не увеличивается: target = %v", d.slots[1].target)
	}
}

func TestItemOperationsKeepStateInSync(t *testing.T) {
	d, _, _ := newTestDock(t, 2, 300)
	outdated := &fairy.Image{}
	d.slots[0].icon = outdated
	oldKey := iconKey(d.slots[0].item.Path)
	d.icons[oldKey] = outdated
	d.hoverIdx = 1

	if !d.addItem(`C:\new.exe`, 0) {
		t.Fatal("addItem не добавил элемент")
	}
	if len(d.slots) != 3 || len(d.cfg.Items) != 3 {
		t.Fatalf("после добавления: slots=%d cfg=%d", len(d.slots), len(d.cfg.Items))
	}
	if d.slots[0].item.Path != `C:\new.exe` || d.cfg.Items[0].Path != `C:\new.exe` {
		t.Errorf("элемент вставлен не туда: slot=%q cfg=%q", d.slots[0].item.Path, d.cfg.Items[0].Path)
	}
	if d.hoverIdx != 2 {
		t.Errorf("hoverIdx после вставки = %d, хотели 2", d.hoverIdx)
	}

	// Удаляем старый слот с закэшированной иконкой: hover сдвигается,
	// а иконка без других пользователей уходит из кэша.
	if !d.removeSlot(1) {
		t.Fatal("removeSlot не удалил элемент")
	}
	if d.hoverIdx != 1 {
		t.Errorf("hoverIdx после удаления = %d, хотели 1", d.hoverIdx)
	}
	if _, ok := d.icons[oldKey]; ok {
		t.Error("иконка удалённого элемента осталась в кэше")
	}
	if len(d.slots) != 2 || len(d.cfg.Items) != 2 {
		t.Fatalf("после удаления: slots=%d cfg=%d", len(d.slots), len(d.cfg.Items))
	}

	// Перестановка синхронна в слотах и конфиге.
	newIdx := d.moveSlot(0, 1)
	if newIdx != 1 || d.slots[1].item.Path != `C:\new.exe` || d.cfg.Items[1].Path != `C:\new.exe` {
		t.Errorf("moveSlot(0,1) = %d, slots=%q cfg=%q", newIdx, d.slots[1].item.Path, d.cfg.Items[1].Path)
	}
}
