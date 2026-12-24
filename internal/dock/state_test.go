package dock

import (
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"path/filepath"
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
	shows   int
	hides   int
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

func (w *fakeWindow) Show() { w.shows++ }

func (w *fakeWindow) Hide() { w.hides++ }

func (w *fakeWindow) SetColors(dark bool, background, text fairy.Color) {}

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
	work         win32.Rect
	x, y         int
	cursorOK     bool
	bounds       []bounds
	trims        int
	foreground   uintptr
	autostart    bool
	autostartExe string
}

func (p *fakePlatform) WorkArea() (win32.Rect, error) { return p.work, nil }

func (p *fakePlatform) CursorPos() (int, int, bool) { return p.x, p.y, p.cursorOK }

func (p *fakePlatform) SetClientRect(hwnd uintptr, x, y, w, h int) error {
	p.bounds = append(p.bounds, bounds{x: x, y: y, w: w, h: h})
	return nil
}

func (p *fakePlatform) ShowNoActivate(hwnd uintptr) {}

func (p *fakePlatform) ShowTopmostNoActivate(hwnd uintptr) {}

func (p *fakePlatform) UpdateWindow(hwnd uintptr) {}

func (p *fakePlatform) FlushDwm() {}

func (p *fakePlatform) ShellOpen(path string) error { return nil }

func (p *fakePlatform) SetAutostart(enabled bool, exePath string) error {
	p.autostart = enabled
	p.autostartExe = exePath
	return nil
}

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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := newDock(w, p, func(string) (image.Image, error) { return nil, errors.New("нет значка") }, cfg, "", logger)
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

func TestStepHoverKeepsZoomAndHidesLabelDuringFileDrag(t *testing.T) {
	d, _, _ := newTestDock(t, 3, 300)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	b := d.desiredBounds()
	d.winX, d.winY, d.winW, d.winH = b.x, b.y, b.w, b.h

	m := d.metrics()
	restTop, _ := restLayout(m)
	d.cursorX = 10
	d.cursorY = slotCenterY(m, restTop, 1) // центр второй иконки

	d.file.active = true
	d.stepHover()
	if d.hoverIdx != -1 {
		t.Errorf("во время перетаскивания файлов hoverIdx = %d, хотели -1", d.hoverIdx)
	}
	if d.items.slots[1].target <= m.base {
		t.Errorf("во время перетаскивания файлов иконка не увеличивается: target = %v", d.items.slots[1].target)
	}

	d.file.active = false
	d.stepHover()
	if d.hoverIdx != 1 {
		t.Errorf("без перетаскивания hoverIdx = %d, хотели 1", d.hoverIdx)
	}
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func TestDragSmoothlyCollapsesGapOnRemove(t *testing.T) {
	d, _, p := newTestDock(t, 3, 300)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.applyBoundsNow()
	m := d.metrics()
	restTop, _ := restLayout(m)
	ox, oy := d.appliedOrigin()
	lay := d.layout()
	ic := lay.icons[1]
	cy := oy + ic.y + ic.h/2
	cx := ox + ic.x + ic.w/2
	if !d.startDrag(1, fairy.DragEvent{Phase: fairy.DragStart, X: cx - ox, Y: cy - oy}) {
		t.Fatal("startDrag не начался")
	}
	initialGap := d.drag.gap
	// Пока курсор над панелью, промежуток не уменьшается.
	for range 30 {
		d.stepDrag(1.0 / 60)
	}
	if d.drag.gap != initialGap {
		t.Errorf("промежуток на панели изменился: %v -> %v", initialGap, d.drag.gap)
	}
	// Уводим иконку вправо, в зону удаления.
	d.items.slots[1].icon = &fairy.Image{}
	p.x, p.y = 300, int(restTop+10)
	d.onIconDrag(1, fairy.DragEvent{Phase: fairy.DragMove, X: 300, Y: restTop + 10})
	if !d.drag.overRemove {
		t.Fatal("курсор не попал в зону удаления")
	}
	for range 60 {
		d.stepDrag(1.0 / 60)
	}
	if d.drag.gap >= initialGap*0.1 {
		t.Errorf("промежуток не сжался: %v (был %v)", d.drag.gap, initialGap)
	}
	d.onIconDrag(1, fairy.DragEvent{Phase: fairy.DragEnd, X: 300, Y: restTop + 10})
	if len(d.items.slots) != 2 {
		t.Fatalf("элемент не удалён: slots=%d", len(d.items.slots))
	}
	if d.ghost == nil {
		t.Fatal("после удаления не запущено рассыпание иконки")
	}
	d.stepGhost(ghostDuration)
	if d.ghost != nil {
		t.Error("рассыпание иконки не завершилось")
	}
}

func TestDragStartDoesNotJump(t *testing.T) {
	d, _, p := newTestDock(t, 5, 300)
	d.shown.Store(true)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	m := d.metrics()
	restTop, _ := restLayout(m)
	d.cursorX, d.cursorY = 20, slotCenterY(m, restTop, 1)
	p.x, p.y = 20, int(d.cursorY)
	d.applyBoundsNow()
	for range 120 {
		d.stepHover()
		d.stepSizes(1.0 / 60)
	}
	d.applyBoundsNow()
	ox, oy := d.appliedOrigin()
	normal := d.layout()
	ic := normal.icons[1]
	// Хватаем иконку за правый верхний край: раньше это могло сразу
	// включить зону удаления или пересчитать слот вставки.
	boundsBefore := len(p.bounds)
	ev := fairy.DragEvent{Phase: fairy.DragStart, X: ic.x + ic.w - 2, Y: ic.y + 2}
	if !d.startDrag(1, ev) {
		t.Fatal("startDrag не начался")
	}
	if len(p.bounds) != boundsBefore {
		t.Fatal("окно изменило размер при начале перетаскивания")
	}
	if d.drag.overRemove {
		t.Fatal("захват иконки в панели сразу включил удаление")
	}
	if d.drag.target != 1 {
		t.Fatalf("позиция вставки при захвате = %d, хотели 1", d.drag.target)
	}
	ox2, oy2 := d.appliedOrigin()
	drag := d.layout()
	if diff := absF((oy2 + drag.barY) - (oy + normal.barY)); diff > 0.01 {
		t.Errorf("верх панели прыгнул на %v", diff)
	}
	if diff := absF(drag.barH - normal.barH); diff > 0.01 {
		t.Errorf("высота панели прыгнула на %v", diff)
	}
	if diff := absF((ox2 + drag.barX) - (ox + normal.barX)); diff > 0.01 {
		t.Errorf("панель прыгнула по X на %v", diff)
	}
	for j := range normal.icons {
		if j == 1 {
			continue
		}
		if diff := absF((oy2 + drag.icons[j].y) - (oy + normal.icons[j].y)); diff > 0.01 {
			t.Errorf("иконка %d прыгнула по Y на %v", j, diff)
		}
		if diff := absF((ox2 + drag.icons[j].x) - (ox + normal.icons[j].x)); diff > 0.01 {
			t.Errorf("иконка %d прыгнула по X на %v", j, diff)
		}
	}
	for range 5 {
		d.stepDrag(1.0 / 60)
	}
	_, oy3 := d.appliedOrigin()
	after := d.layout()
	for j := range normal.icons {
		if j == 1 {
			continue
		}
		if diff := absF((oy3 + after.icons[j].y) - (oy + normal.icons[j].y)); diff > 0.01 {
			t.Errorf("иконка %d сдвинулась после захвата на %v", j, diff)
		}
	}
}

func TestDragStartWhileSlidingKeepsPlace(t *testing.T) {
	d, _, _ := newTestDock(t, 3, 300)
	d.shown.Store(true)
	d.slideTarget = 1
	d.slide.Set([4]float32{0.85})
	d.applyBoundsNow()
	ox, oy := d.appliedOrigin()
	normal := d.layout()
	ic := normal.icons[1]
	if !d.startDrag(1, fairy.DragEvent{Phase: fairy.DragStart, X: ic.x + ic.w/2, Y: ic.y + ic.h/2}) {
		t.Fatal("startDrag не начался")
	}
	ox2, oy2 := d.appliedOrigin()
	drag := d.layout()
	if diff := absF((ox2 + drag.barX) - (ox + normal.barX)); diff > 0.6 {
		t.Errorf("панель прыгнула при захвате во время выезда на %v", diff)
	}
	if diff := absF((oy2 + drag.barY) - (oy + normal.barY)); diff > 0.01 {
		t.Errorf("верх панели прыгнул при захвате во время выезда на %v", diff)
	}
	for j := range normal.icons {
		if j == 1 {
			continue
		}
		if diff := absF((ox2 + drag.icons[j].x) - (ox + normal.icons[j].x)); diff > 0.6 {
			t.Errorf("иконка %d прыгнула по X на %v", j, diff)
		}
		if diff := absF((oy2 + drag.icons[j].y) - (oy + normal.icons[j].y)); diff > 0.01 {
			t.Errorf("иконка %d прыгнула по Y на %v", j, diff)
		}
	}
}

func TestDragZoomFollowsDraggedIcon(t *testing.T) {
	d, _, p := newTestDock(t, 5, 300)
	d.shown.Store(true)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	m := d.metrics()
	restTop, _ := restLayout(m)
	d.cursorX, d.cursorY = 20, slotCenterY(m, restTop, 1)
	p.x, p.y = 20, int(d.cursorY)
	d.applyBoundsNow()
	for range 120 {
		d.stepHover()
		d.stepSizes(1.0 / 60)
	}
	lay := d.layout()
	ic := lay.icons[1]
	if !d.startDrag(1, fairy.DragEvent{Phase: fairy.DragStart, X: ic.x + ic.w/2, Y: ic.y + ic.h/2}) {
		t.Fatal("startDrag не начался")
	}
	// Ведём иконку вниз, к четвёртому слоту.
	moveY := slotCenterY(m, restTop, 3) + d.drag.offY
	p.x, p.y = int(ic.x+ic.w/2), int(moveY)
	d.onIconDrag(1, fairy.DragEvent{Phase: fairy.DragMove, X: ic.x + ic.w/2, Y: moveY})
	for range 120 {
		d.updateDragZoom()
		d.stepSizes(1.0 / 60)
		d.stepDrag(1.0 / 60)
	}
	if got := d.items.slots[3].target; got < m.base+30 {
		t.Errorf("иконка рядом с перетаскиваемой не увеличилась: target = %v", got)
	}
	if got := d.items.slots[0].target; got > m.base+1 {
		t.Errorf("далёкая иконка не уменьшилась: target = %v", got)
	}
	if got := d.items.slots[1].target; got != d.drag.size {
		t.Errorf("размер перетаскиваемой иконки изменился: target = %v, захват %v", got, d.drag.size)
	}
}

func TestDragRemoveUsesIconCenter(t *testing.T) {
	d, _, p := newTestDock(t, 3, 300)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.applyBoundsNow()
	lay := d.layout()
	ic := lay.icons[1]
	if !d.startDrag(1, fairy.DragEvent{Phase: fairy.DragStart, X: ic.x + ic.w - 2, Y: ic.y + ic.h/2}) {
		t.Fatal("startDrag не начался")
	}
	// Курсор правее порога удаления, но центр иконки ещё на панели.
	p.x, p.y = int(d.drag.x+40), int(d.drag.y)
	d.onIconDrag(1, fairy.DragEvent{Phase: fairy.DragMove, X: d.drag.x + 40, Y: d.drag.y})
	if d.drag.overRemove {
		t.Fatal("удаление включилось, пока центр иконки на панели")
	}
}

func TestFileDragPreviewAndDrop(t *testing.T) {
	d, _, p := newTestDock(t, 3, 300)
	d.cfgPath = filepath.Join(t.TempDir(), "config.json")
	d.shown.Store(true)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.applyBoundsNow()
	m := d.metrics()
	restTop, _ := restLayout(m)
	d.cursorX, d.cursorY = 20, slotCenterY(m, restTop, 1)
	p.x, p.y = 20, int(d.cursorY)
	before := d.layout()
	_, oyBefore := d.appliedOrigin()

	// Файлы входят в окно: на первом кадре раскладка не меняется.
	d.syncFileDrag(true, 1)
	if !d.file.preview || !d.file.active {
		t.Fatal("предпросмотр вставки не включился")
	}
	first := d.layout()
	if diff := absF(first.barH - before.barH); diff > 0.01 {
		t.Errorf("высота панели прыгнула при входе файлов: %v", diff)
	}
	if diff := absF(first.barY - before.barY); diff > 0.01 {
		t.Errorf("верх панели прыгнул при входе файлов: %v", diff)
	}
	for range 90 {
		d.stepFilePreview(1.0 / 60)
	}
	if diff := absF(d.file.gap - m.pitch()); diff > 1 {
		t.Fatalf("промежуток не раскрылся: %v (хотели %v)", d.file.gap, m.pitch())
	}
	if d.file.target != 1 {
		t.Fatalf("позиция вставки = %d, хотели 1", d.file.target)
	}
	preview := d.layout()
	previewTop := preview.winTopWork + preview.barY
	previewIcons := make([]float32, len(preview.icons))
	for i, ic := range preview.icons {
		previewIcons[i] = preview.winTopWork + ic.y
	}
	if preview.barH <= before.barH {
		t.Errorf("панель не выросла под промежуток: %v -> %v", before.barH, preview.barH)
	}

	d.onFileDrop(fairy.FileDrop{
		Paths: []string{`C:\newfile.txt`},
		X:     20,
		Y:     d.cursorY - oyBefore,
	})
	if len(d.items.slots) != 4 || d.items.slots[1].item.Path != `C:\newfile.txt` {
		t.Fatalf("новый элемент не вставлен на позицию 1: %+v", d.items.slots)
	}
	if d.file.preview || d.file.active {
		t.Error("предпросмотр не сброшен после добавления")
	}
	after := d.layout()
	if diff := absF((after.winTopWork + after.barY) - previewTop); diff > 0.01 {
		t.Errorf("верх панели прыгнул после добавления на %v", diff)
	}
	if diff := absF(after.barH - preview.barH); diff > 0.01 {
		t.Errorf("высота панели прыгнула после добавления на %v", diff)
	}
	// Старые иконки остались на своих местах, новая — в промежутке.
	mapping := map[int]int{0: 0, 2: 1, 3: 2}
	for afterIdx, previewIdx := range mapping {
		if diff := absF((after.winTopWork + after.icons[afterIdx].y) - previewIcons[previewIdx]); diff > 0.01 {
			t.Errorf("иконка %d прыгнула на %v", afterIdx, diff)
		}
	}
}

func TestDragOverlayShownAndHidden(t *testing.T) {
	d, _, p := newTestDock(t, 2, 300)
	ov := &fakeWindow{scale: 1}
	d.overlay.win = ov
	d.shown.Store(true)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.applyBoundsNow()
	m := d.metrics()
	d.overlay.w, d.overlay.h = d.overlaySize(m)
	ox, oy := d.appliedOrigin()
	lay := d.layout()
	ic := lay.icons[0]
	p.x, p.y = 20, int(ic.y+ic.h/2)
	if !d.startDrag(0, fairy.DragEvent{Phase: fairy.DragStart, X: ic.x + ic.w/2, Y: ic.y + ic.h/2}) {
		t.Fatal("startDrag не начался")
	}
	scene := d.overlayScene(m)
	if scene.icon == nil {
		t.Fatal("в оверлее нет перетаскиваемой иконки")
	}
	if diff := absF(scene.icon.x + scene.icon.w/2 - (ox + ic.x + ic.w/2)); diff > 0.01 {
		t.Errorf("иконка в оверлее прыгнула по X на %v", diff)
	}
	if diff := absF(scene.icon.y + scene.icon.h/2 - (oy + ic.y + ic.h/2)); diff > 0.01 {
		t.Errorf("иконка в оверлее прыгнула по Y на %v", diff)
	}
	if scene.icon.w != ic.w {
		t.Errorf("размер иконки в оверлее %v, был %v", scene.icon.w, ic.w)
	}
	// Кадр строится за экраном, после чего окно переносится на экран.
	if d.OverlayView(nil) == nil {
		t.Fatal("View оверлея пуст")
	}
	ov.runPosted()
	if !d.overlay.on || ov.updates == 0 {
		t.Fatalf("окно перетаскивания не показано: on=%v updates=%d", d.overlay.on, ov.updates)
	}
	// Пока иконка перетаскивается, основной док остаётся компактным.
	mainLay := d.layout()
	if mainLay.winW >= 900 || mainLay.winH >= 900 {
		t.Errorf("основное окно неожиданно большое: %vx%v", mainLay.winW, mainLay.winH)
	}
	d.onIconDrag(0, fairy.DragEvent{Phase: fairy.DragEnd, Canceled: true})
	if d.overlay.on {
		t.Error("после отмены перетаскивания оверлей не скрыт")
	}
}

func TestSettingsMenuAndApply(t *testing.T) {
	d, _, p := newTestDock(t, 2, 300)
	d.cfgPath = filepath.Join(t.TempDir(), "config.json")
	sw := &fakeWindow{scale: 1}
	d.settings = sw
	items := d.menuItems()
	if len(items) == 0 || items[0].Label != "Настройки…" || items[0].OnClick == nil {
		t.Fatalf("в меню нет пункта настроек: %+v", items)
	}
	items[0].OnClick()
	if sw.shows != 1 || sw.updates == 0 {
		t.Fatalf("окно настроек не открыто: shows=%d updates=%d", sw.shows, sw.updates)
	}

	d.shown.Store(true)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.applyBoundsNow()
	d.cfg.IconSize = 64
	d.cfg.ZoomSize = 160
	d.cfg.Padding = 12
	d.applySettings()
	if d.cfg.ZoomSize != 160 {
		t.Fatalf("zoomSize изменился: %v, хотели 160", d.cfg.ZoomSize)
	}
	// Ползунки независимы: zoomSize можно выставить меньше iconSize.
	d.cfg.ZoomSize = 48
	d.applySettings()
	if d.cfg.ZoomSize != 48 {
		t.Fatalf("zoomSize ограничен iconSize: %v", d.cfg.ZoomSize)
	}
	d.cfg.ZoomSize = 160
	d.applySettings()
	lay := d.layout()
	if lay.barW != 64+2*12 {
		t.Errorf("ширина панели не применилась: %v", lay.barW)
	}
	if d.SettingsView(nil) == nil {
		t.Fatal("View настроек пуст")
	}
	d.setAutostart(true)
	if !d.cfg.Autostart || !p.autostart {
		t.Fatalf("автозагрузка не включилась: cfg=%v platform=%v", d.cfg.Autostart, p.autostart)
	}
	d.CloseSettings()
	if sw.hides != 1 {
		t.Errorf("окно настроек не скрыто: hides=%d", sw.hides)
	}
	d.resetSettings()
	if d.cfg.IconSize != config.Default().IconSize || d.cfg.Padding != config.Default().Padding || d.cfg.Autostart || p.autostart {
		t.Errorf("сброс настроек не сработал: %+v", d.cfg)
	}
}

func TestSettingsKeepsDockVisible(t *testing.T) {
	d, w, p := newTestDock(t, 2, 0)
	d.cfgPath = filepath.Join(t.TempDir(), "config.json")
	sw := &fakeWindow{scale: 1}
	d.settings = sw
	d.shown.Store(true)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.applyBoundsNow()
	// Курсор ушёл в окно настроек, то есть вне панели.
	p.x, p.y = 500, 500

	d.showSettings()
	if !d.pinned {
		t.Fatal("док не закреплён при открытии настроек")
	}
	if !d.shown.Load() || d.slideTarget != 1 {
		t.Fatalf("после открытия настроек док не на виду: shown=%v target=%v", d.shown.Load(), d.slideTarget)
	}
	// Даже спустя много кадров вне панели док не должен уезжать.
	for i := 0; i < 120; i++ {
		w.runPosted()
		if !d.frameTick(0.02) {
			d.ticking.Store(false)
			break
		}
	}
	if !d.shown.Load() || d.slideTarget != 1 || d.slide.Current()[0] != 1 {
		t.Fatalf("при открытых настройках док спрятался: shown=%v target=%v slide=%v",
			d.shown.Load(), d.slideTarget, d.slide.Current()[0])
	}

	// После закрытия настроек автоскрытие снова работает.
	d.CloseSettings()
	if d.pinned || sw.hides != 1 {
		t.Fatalf("окно настроек не закрыто: pinned=%v hides=%d", d.pinned, sw.hides)
	}
	for i := 0; i < 200 && d.shown.Load(); i++ {
		if !d.frameTick(0.02) {
			d.ticking.Store(false)
			break
		}
		w.runPosted()
	}
	w.runPosted()
	if d.shown.Load() {
		t.Fatal("после закрытия настроек док не спрятался")
	}
}

func TestAcceptDroppedFiles(t *testing.T) {
	if acceptDroppedFiles(nil) {
		t.Error("пустой список файлов должен отклоняться")
	}
	if !acceptDroppedFiles([]string{`C:\a.txt`, `C:\b.png`, `C:\c.mp4`, `C:\folder`}) {
		t.Error("файлы любых типов должны приниматься")
	}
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
	d.cursorY = slotCenterY(m, restTop, 1)

	panelW := m.base + 2*m.pad
	panelH := panelHeight(m)
	baseLay := d.layout()
	baseBounds := d.desiredBounds()
	if baseLay.barW != panelW || baseLay.barH != panelH {
		t.Fatalf("в покое подложка %vx%v, хотели %vx%v", baseLay.barW, baseLay.barH, panelW, panelH)
	}

	// Увеличение любой иконки не меняет высоту подложки и границы окна:
	// резерв и прозрачный запас окна постоянны.
	checkFixed := func(name string, lay layout, b bounds) {
		t.Helper()
		if lay.barW != panelW {
			t.Errorf("%s: ширина подложки изменилась: %v, хотели %v", name, lay.barW, panelW)
		}
		if lay.barH != baseLay.barH {
			t.Errorf("%s: высота подложки изменилась: %v, была %v", name, lay.barH, baseLay.barH)
		}
		if absF(lay.barY+lay.barH/2-(baseLay.barY+baseLay.barH/2)) > 0.01 {
			t.Errorf("%s: центр подложки сместился: %v -> %v", name, baseLay.barY+baseLay.barH/2, lay.barY+lay.barH/2)
		}
		if b.y != baseBounds.y || b.h != baseBounds.h || b.x != baseBounds.x {
			t.Errorf("%s: окно изменило вертикальные границы: было %+v, стало %+v", name, baseBounds, b)
		}
		if lay.barY < 0 || lay.barY+lay.barH > lay.winH {
			t.Errorf("%s: подложка вышла за окно: barY=%v barH=%v winH=%v", name, lay.barY, lay.barH, lay.winH)
		}
		// Иконки идут вплотную с промежутком и не накладываются друг на друга.
		for i := 1; i < len(lay.icons); i++ {
			want := lay.icons[i-1].y + lay.icons[i-1].h + m.spacing
			if absF(lay.icons[i].y-want) > 0.01 {
				t.Errorf("%s: стык иконок %d: %v, хотели %v", name, i, lay.icons[i].y, want)
			}
		}
		// Иконки могут выступать за подложку, но обязаны помещаться в окно.
		first := lay.icons[0]
		last := lay.icons[len(lay.icons)-1]
		if first.y < -0.01 || last.y+last.h > lay.winH+0.01 {
			t.Errorf("%s: иконки выходят за окно: %v..%v при winH=%v", name, first.y, last.y+last.h, lay.winH)
		}
	}

	d.items.slots[1].size.Set([4]float32{112})
	lay := d.layout()
	b := d.desiredBounds()
	checkFixed("средняя", lay, b)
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

	d.items.slots[1].size.Set([4]float32{m.base})
	d.items.slots[0].size.Set([4]float32{112})
	edgeLay := d.layout()
	checkFixed("верхняя крайняя", edgeLay, d.desiredBounds())

	d.items.slots[0].size.Set([4]float32{m.base})
	d.items.slots[2].size.Set([4]float32{112})
	bottomLay := d.layout()
	checkFixed("нижняя крайняя", bottomLay, d.desiredBounds())
}

func TestHoverCentralIconsKeepsPanelHeight(t *testing.T) {
	d, _, _ := newTestDock(t, 6, 300)
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	d.applyBoundsNow()
	m := d.metrics()
	restTop, restBottom := restLayout(m)
	restH := restBottom - restTop
	restCenter := (restTop + restBottom) / 2

	d.cursorX = 10
	center3 := slotCenterY(m, restTop, 2)
	center4 := slotCenterY(m, restTop, 3)

	// Наводим на третью иконку и даём увеличение досчитаться.
	d.cursorY = center3
	d.stepHover()
	for range 120 {
		d.stepSizes(1.0 / 60)
	}
	startLay := d.layout()
	_, oy := d.appliedOrigin()
	outer0 := oy + startLay.icons[0].y + startLay.icons[0].h/2
	outerLast := startLay.winTopWork + startLay.icons[5].y + startLay.icons[5].h/2

	// Ведём курсор от центра третьей иконки к центру четвёртой: подложка и
	// крайние иконки неподвижны, локальная группа перекладывается без наложений.
	for step := 1; step <= 40; step++ {
		d.cursorY = center3 + (center4-center3)*float32(step)/40
		d.stepHover()
		for range 3 {
			d.stepSizes(1.0 / 60)
		}
		lay := d.layout()
		if absF(lay.barH-restH) > 0.01 {
			t.Fatalf("высота подложки изменилась на центральной иконке: %v, была %v", lay.barH, restH)
		}
		if absF(oy+lay.barY+lay.barH/2-restCenter) > 0.01 {
			t.Fatalf("центр подложки сместился: %v, хотели %v", oy+lay.barY+lay.barH/2, restCenter)
		}
		if c := lay.winTopWork + lay.icons[0].y + lay.icons[0].h/2; absF(c-outer0) > 0.01 {
			t.Fatalf("верхняя крайняя иконка сдвинулась: %v -> %v", outer0, c)
		}
		if c := lay.winTopWork + lay.icons[5].y + lay.icons[5].h/2; absF(c-outerLast) > 0.01 {
			t.Fatalf("нижняя крайняя иконка сдвинулась: %v -> %v", outerLast, c)
		}
		for i := 1; i < len(lay.icons); i++ {
			want := lay.icons[i-1].y + lay.icons[i-1].h + m.spacing
			if absF(lay.icons[i].y-want) > 0.01 {
				t.Fatalf("иконки наложились или разошлись: %d: %v, хотели %v", i, lay.icons[i].y, want)
			}
		}
	}
	// На крайней иконке подложка тоже остаётся постоянной, а иконка помещается
	// в пределах окна.
	d.cursorY = slotCenterY(m, restTop, 0)
	d.stepHover()
	for range 120 {
		d.stepSizes(1.0 / 60)
	}
	edge := d.layout()
	if absF(edge.barH-restH) > 0.01 {
		t.Errorf("высота подложки изменилась на крайней иконке: %v, была %v", edge.barH, restH)
	}
	if edge.icons[0].y < -0.01 || edge.icons[len(edge.icons)-1].y+edge.icons[len(edge.icons)-1].h > edge.winH+0.01 {
		t.Errorf("крайняя иконка вышла за окно")
	}
	for i := 1; i < len(edge.icons); i++ {
		want := edge.icons[i-1].y + edge.icons[i-1].h + m.spacing
		if absF(edge.icons[i].y-want) > 0.01 {
			t.Fatalf("на крайней иконке есть наложение: %d: %v, хотели %v", i, edge.icons[i].y, want)
		}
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
