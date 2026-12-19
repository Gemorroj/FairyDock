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
	for i, s := range d.items.slots {
		if s.target != m.base {
			t.Errorf("слот %d: target = %v, хотели базовый %v", i, s.target, m.base)
		}
	}

	d.fileDrag = false
	d.stepHover()
	if d.hoverIdx != 1 {
		t.Errorf("без перетаскивания hoverIdx = %d, хотели 1", d.hoverIdx)
	}
	if d.items.slots[1].target <= m.base {
		t.Errorf("наведённая иконка не увеличивается: target = %v", d.items.slots[1].target)
	}
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func TestLaunchStartsBounce(t *testing.T) {
	d, w, _ := newTestDock(t, 2, 300)
	d.launch(1)
	if d.items.slots[1].bounce != bounceDuration {
		t.Errorf("после клика bounce = %v, хотели %v", d.items.slots[1].bounce, bounceDuration)
	}
	if !d.ticking.Load() || !w.ticking {
		t.Error("после клика должен запуститься тик для анимации прыжка")
	}

	d.stepBounce(bounceDuration * 0.25)
	lay := d.layout()
	pad := d.metrics().pad
	if off := lay.icons[1].x - pad; off <= 0 {
		t.Errorf("иконка не отпрыгнула: смещение %v", off)
	}
	if lay.winW < lay.icons[1].x+lay.icons[1].w {
		t.Errorf("окно %v не вмещает прыгающую иконку", lay.winW)
	}

	d.stepBounce(bounceDuration)
	if d.items.slots[1].bounce != 0 {
		t.Errorf("прыжок не завершился: bounce = %v", d.items.slots[1].bounce)
	}
	if off := d.layout().icons[1].x - pad; off != 0 {
		t.Errorf("после прыжка смещение %v, хотели 0", off)
	}
}

func TestLayoutGrowsPanelWithoutMovingWindow(t *testing.T) {
	d, _, _ := newTestDock(t, 3, 300)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	m := d.metrics()
	restTop, _ := restLayout(m)
	d.cursorX = 10
	d.cursorY = restTop + m.pad + 1.5*m.base

	panelW := m.base + 2*m.pad
	panelH := 3*m.base + 2*m.pad
	baseLay := d.layout()
	baseBounds := d.desiredBounds()
	if baseLay.barW != panelW || baseLay.barH != panelH {
		t.Fatalf("в покое подложка %vx%v, хотели %vx%v", baseLay.barW, baseLay.barH, panelW, panelH)
	}

	// Увеличиваем среднюю иконку — высота подложки растёт синхронно,
	// ширина остаётся прежней, а вертикальные границы окна не меняются.
	d.items.slots[1].size.Set([4]float32{112})
	lay := d.layout()
	b := d.desiredBounds()
	if lay.barW != panelW {
		t.Errorf("ширина подложки изменилась: %v, хотели %v", lay.barW, panelW)
	}
	if lay.barH <= baseLay.barH {
		t.Errorf("высота подложки не выросла: %v, была %v", lay.barH, baseLay.barH)
	}
	if absF(lay.barY+lay.barH/2-(baseLay.barY+baseLay.barH/2)) > 0.01 {
		t.Errorf("центр подложки сместился: %v -> %v", baseLay.barY+baseLay.barH/2, lay.barY+lay.barH/2)
	}
	if b.y != baseBounds.y || b.h != baseBounds.h || b.x != baseBounds.x {
		t.Errorf("окно изменило вертикальные границы: было %+v, стало %+v", baseBounds, b)
	}
	if lay.barY < 0 || lay.barY+lay.barH > lay.winH {
		t.Errorf("подложка вышла за окно: barY=%v barH=%v winH=%v", lay.barY, lay.barH, lay.winH)
	}
	ic := lay.icons[1]
	if ic.w <= m.base {
		t.Fatalf("иконка не увеличилась: %v", ic.w)
	}
	if ic.x+ic.w <= lay.barW {
		t.Errorf("итог иконки %v не выходит за подложку %v", ic.x+ic.w, lay.barW)
	}
	if lay.winW < ic.x+ic.w || lay.winH < ic.y+ic.h {
		t.Errorf("окно %vx%v не вмещает увеличенную иконку", lay.winW, lay.winH)
	}
}

func TestItemOperationsKeepStateInSync(t *testing.T) {
	d, _, _ := newTestDock(t, 2, 300)
	outdated := &fairy.Image{}
	d.items.slots[0].icon = outdated
	oldKey := iconKey(d.items.slots[0].item.Path)
	d.icons.put(oldKey, outdated)
	d.hoverIdx = 1

	if !d.addItem(`C:\new.exe`, 0) {
		t.Fatal("addItem не добавил элемент")
	}
	if len(d.items.slots) != 3 || len(d.cfg.Items) != 3 {
		t.Fatalf("после добавления: slots=%d cfg=%d", len(d.items.slots), len(d.cfg.Items))
	}
	if d.items.slots[0].item.Path != `C:\new.exe` || d.cfg.Items[0].Path != `C:\new.exe` {
		t.Errorf("элемент вставлен не туда: slot=%q cfg=%q", d.items.slots[0].item.Path, d.cfg.Items[0].Path)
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
	if d.icons.has(oldKey) {
		t.Error("иконка удалённого элемента осталась в кэше")
	}
	if len(d.items.slots) != 2 || len(d.cfg.Items) != 2 {
		t.Fatalf("после удаления: slots=%d cfg=%d", len(d.items.slots), len(d.cfg.Items))
	}

	// Перестановка синхронна в слотах и конфиге.
	newIdx := d.moveSlot(0, 1)
	if newIdx != 1 || d.items.slots[1].item.Path != `C:\new.exe` || d.cfg.Items[1].Path != `C:\new.exe` {
		t.Errorf("moveSlot(0,1) = %d, slots=%q cfg=%q", newIdx, d.items.slots[1].item.Path, d.cfg.Items[1].Path)
	}

	// Позиция вне диапазона прижимается к концу и в конфиге, и в слотах.
	if !d.addItem(`C:\last.exe`, 99) {
		t.Fatal("addItem с позицией за пределами списка не сработал")
	}
	if got := d.items.slots[len(d.items.slots)-1].item.Path; got != `C:\last.exe` {
		t.Errorf("элемент вне диапазона вставлен не в конец: %q", got)
	}
	if got := d.cfg.Items[len(d.cfg.Items)-1].Path; got != `C:\last.exe` {
		t.Errorf("в конфиге элемент вне диапазона не в конце: %q", got)
	}
}
