package dock

import (
	"context"
	"log/slog"
	"math"
	"time"

	"github.com/myparsleycat/fairy"
	"github.com/myparsleycat/fairy/motion"
)

// slideMotion — плавный выезд панели: быстрое начало и мягкое торможение.
var slideMotion = motion.Bezier(slideDuration, 0.2, 0.7, 0.3, 1)

// bounds — прямоугольник клиентской области окна в физических пикселях экрана.
type bounds struct{ x, y, w, h int }

// reveal показывает док (панель выезжает слева), даже если курсор не у края
// экрана. Если док уже показан, продлевает время до автоскрытия; если он
// в этот момент уезжает, разворачивает анимацию обратно. Вызывать на UI-потоке.
func (d *Dock) reveal() {
	if d.shown.Load() && d.slideTarget > 0 {
		d.hideTimer = 0
		d.ensureTicker()
		return
	}
	d.shown.Store(true)
	d.slideTarget = 1
	d.hideTimer = 0
	d.slide.Step([4]float32{1}, slideMotion, 0) // начинаем движение из текущей точки
	d.ensureTicker()
	d.w.Update()
}

// show — reveal по запросу наблюдателя за курсором: показывает док, только
// если курсор всё ещё в полосе активации. Вызывать на UI-потоке.
func (d *Dock) show() {
	d.activatePending.Store(false)
	if d.shown.Load() && d.slideTarget > 0 {
		return
	}
	zone := d.zone.Load()
	x, y, ok := d.pf.CursorPos()
	if !ok || zone == nil || !zone.contains(x, y) {
		return
	}
	d.reveal()
}

// ensureTicker включает покадровый тик, если он ещё не запущен. UI-поток.
func (d *Dock) ensureTicker() {
	if d.ticking.Load() {
		return
	}
	d.ticking.Store(true)
	d.w.Tick("frame", d.frameTick)
}

// wake перезапускает тик после простоя, когда курсор сдвинулся. UI-поток.
func (d *Dock) wake() {
	d.wakePending.Store(false)
	if d.modalOpen || !d.shown.Load() || d.ticking.Load() {
		return
	}
	d.ensureTicker()
}

// watchCursor следит за курсором (тик при этом может стоять):
//   - док спрятан: курсор у левого края на высоте панели → показать док;
//   - док показан и всё успокоилось (тик остановлен): сдвиг курсора → разбудить тик.
func (d *Dock) watchCursor() {
	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	lastX, lastY := -1, -1
	for range ticker.C {
		x, y, ok := d.pf.CursorPos()
		if !ok {
			continue
		}
		if !d.shown.Load() {
			lastX, lastY = x, y
			if d.activatePending.Load() {
				continue
			}
			zone := d.zone.Load()
			if zone == nil || !zone.contains(x, y) {
				continue
			}
			if d.activatePending.Swap(true) {
				continue
			}
			fairy.Go(d.show)
			continue
		}
		prevX, prevY := lastX, lastY
		lastX, lastY = x, y
		if d.ticking.Load() || (x == prevX && y == prevY) {
			continue
		}
		if d.wakePending.Swap(true) {
			continue
		}
		fairy.Go(d.wake)
	}
}

// idle сообщает, что док показан, ничего не движется и курсор на панели:
// кадры больше не нужны, пока курсор не сдвинется (разбудит watchCursor).
func (d *Dock) idle() bool {
	if d.drag != nil || d.slideTarget == 0 || !d.slideSettled() {
		return false
	}
	if d.ghost != nil || d.file.preview {
		return false
	}
	for _, s := range d.items.slots {
		if s.size.Moving() || s.bounce > 0 {
			return false
		}
	}
	if d.hideTimer != 0 {
		return false
	}
	// Закреплённый док не прячется, поэтому курсор может быть вне панели —
	// кадры не нужны, пока он не сдвинется.
	if d.pinned {
		return true
	}
	return d.insideBar(d.layout())
}

// frameTick — сердце анимации: fairy вызывает его перед каждым кадром. dt —
// секунды с предыдущего кадра (0 на первом кадре после простоя). Возвращает
// true, пока тик нужен; когда всё успокоилось, останавливается (idle).
func (d *Dock) frameTick(dt float32) bool {
	if d.modalOpen {
		// Открыто меню или окно «О программе»: не двигаем окно и не меняем
		// вид, иначе SetWindowPos поднимет док над меню. Тик возобновит popup.
		d.ticking.Store(false)
		return false
	}
	if dt <= 0 {
		dt = 1.0 / 60.0 // первый кадр после простоя: считаем один кадр
	}
	if x, y, ok := d.pf.CursorPos(); ok {
		d.cursorX = float32(x-d.work.Left) / d.scale
		d.cursorY = float32(y-d.work.Top) / d.scale
	}

	viewChanged := false
	overlayDirty := d.dragMoved
	d.dragMoved = false
	if overlayDirty && !d.overlay.on {
		// Пока оверлей готовится, перетаскиваемая иконка видна в основном окне.
		viewChanged = true
	}
	if d.drag == nil {
		if d.stepHover() {
			viewChanged = true
		}
	} else {
		d.updateDragZoom()
	}
	if d.stepSizes(dt) {
		viewChanged = true
	}
	if d.stepFilePreview(dt) {
		viewChanged = true
	}
	if d.drag != nil && d.stepDrag(dt) {
		viewChanged = true
	}
	if d.stepGhost(dt) {
		viewChanged = true
		overlayDirty = overlayDirty || d.ghost != nil
	}
	if d.stepBounce(dt) {
		viewChanged = true
	}
	d.stepSlide(dt)
	if d.stepAutoHide(dt) {
		viewChanged = true
	}

	if d.hideFinished() {
		d.finishHide()
		d.syncBoundsFromTick() // окончательно ставим окно за край
		d.ticking.Store(false)
		return false
	}
	d.syncBoundsFromTick()
	d.syncOverlay(overlayDirty)
	if viewChanged {
		d.w.Update()
	}
	if d.idle() {
		d.ticking.Store(false)
		return false
	}
	if d.log.Enabled(context.Background(), slog.LevelDebug) {
		lay := d.layout()
		d.log.Debug("кадр",
			"cursor_x", d.cursorX, "cursor_y", d.cursorY,
			"win_x", d.winX, "win_y", d.winY, "win_w", d.winW, "win_h", d.winH,
			"desired", d.desiredBounds(), "slide", d.slide.Current()[0], "hover", d.hoverIdx,
			"bar_x", lay.barX, "bar_y", lay.barY, "bar_w", lay.barW, "bar_h", lay.barH,
			"win_log_w", lay.winW, "win_log_h", lay.winH)
	}
	return true
}

// stepHover обновляет наведение и целевые размеры иконок по позиции курсора.
// Во время перетаскивания файлов подпись скрыта, но увеличение остаётся.
// Возвращает true, если сменилась наведённая иконка или подпись.
func (d *Dock) stepHover() bool {
	m := d.metrics()
	restTop, _ := restLayout(m)
	lay := d.layout()
	ox, oy := d.appliedOrigin()
	lx, ly := d.cursorX-ox, d.cursorY-oy

	oldHover := d.hoverIdx

	inside := d.insideBar(lay)
	zoom := d.slideTarget > 0 && inside
	hover := -1
	if zoom && !d.file.active {
		hover = d.iconAt(lay, lx, ly)
	}
	d.hoverIdx = hover

	if zoom {
		d.applyZoomTargets(m, restTop, d.cursorY, -1, 0)
	} else {
		for _, s := range d.items.slots {
			s.target = m.base
		}
	}
	return oldHover != d.hoverIdx
}

// applyZoomTargets задаёт целевые размеры иконок по курсору. keepIdx >= 0
// сохраняет размер этой иконки (перетаскиваемая иконка).
func (d *Dock) applyZoomTargets(m metrics, restTop, cursorY float32, keepIdx int, keepSize float32) {
	n := len(d.items.slots)
	if cap(d.zoomBuf) < n {
		d.zoomBuf = make([]float32, n)
	}
	d.zoomBuf = d.zoomBuf[:n]
	zoomTargets(m, restTop, cursorY, d.zoomBuf)
	for i, s := range d.items.slots {
		if i == keepIdx {
			s.target = keepSize
			continue
		}
		s.target = d.zoomBuf[i]
	}
}

// stepSizes продвигает пружины размеров иконок к целевым размерам.
// Возвращает true, если хотя бы один размер заметно изменился.
func (d *Dock) stepSizes(dt float32) bool {
	spec := motion.Spring(float32(d.cfg.ZoomDurationMs)/1000, zoomBounce)
	changed := false
	for _, s := range d.items.slots {
		t := s.target
		before := s.size.Current()[0]
		after := s.size.Step([4]float32{t, t, t, t}, spec, dt)[0]
		if math.Abs(float64(after-before)) > 0.005 {
			changed = true
		}
	}
	return changed
}

// stepGhost продвигает рассыпание удалённой иконки.
func (d *Dock) stepGhost(dt float32) bool {
	if d.ghost == nil {
		return false
	}
	d.ghost.time -= dt
	if d.ghost.time <= 0 {
		d.ghost = nil
	}
	return true
}

// stepBounce продвигает прыжки иконок после клика.
// Возвращает true, если хотя бы один прыжок ещё активен.
func (d *Dock) stepBounce(dt float32) bool {
	changed := false
	for _, s := range d.items.slots {
		if s.bounce > 0 {
			s.bounce = max(0, s.bounce-dt)
			changed = true
		}
	}
	return changed
}

// stepSlide двигает панель к slideTarget (0 — за краем, 1 — на месте).
func (d *Dock) stepSlide(dt float32) {
	d.slide.Step([4]float32{d.slideTarget}, slideMotion, dt)
}

// slideSettled сообщает, что панель доехала до целевой позиции.
func (d *Dock) slideSettled() bool {
	return !d.slide.Moving() && d.slide.Current()[0] == d.slideTarget
}

// keepShown сообщает, что док нельзя прятать по таймеру автоскрытия:
// он закреплён на виду или в нём идёт перетаскивание, предпросмотр файлов
// либо рассыпание иконки.
func (d *Dock) keepShown() bool {
	return d.pinned || d.modalOpen || d.drag != nil || d.file.active || d.ghost != nil
}

// stepAutoHide прячет док, когда курсор ушёл с панели и выдержана задержка.
// Возвращает true, если в этом кадре началось скрытие.
func (d *Dock) stepAutoHide(dt float32) bool {
	if d.slideTarget == 0 || d.keepShown() {
		d.hideTimer = 0
		return false
	}
	if !d.slideSettled() {
		// Панель ещё выезжает — не считаем время вне панели.
		d.hideTimer = 0
		return false
	}
	if d.insideBar(d.layout()) {
		d.hideTimer = 0
		return false
	}
	d.hideTimer += dt
	delay := float32(d.cfg.HideDelayMs) / 1000
	if d.hideTimer < delay {
		return false
	}
	d.beginHide()
	return true
}

// beginHide запускает уезд панели за левый край экрана.
func (d *Dock) beginHide() {
	d.slideTarget = 0
	d.hideTimer = 0
	d.hoverIdx = -1
	base := d.cfg.IconSize
	for _, s := range d.items.slots {
		s.target = base
	}
	d.slide.Step([4]float32{0}, slideMotion, 0) // стартуем движение из текущей точки
}

// hideFinished сообщает, что панель доехала за край и док снова спрятан.
func (d *Dock) hideFinished() bool {
	return d.slideTarget == 0 && d.slide.Current()[0] <= 0.0005
}

// finishHide переводит док в состояние «спрятан»: сбрасывает размеры иконок
// и останавливает тик (frameTick вернёт false). Прямоугольник окна применяет
// вызывающий через syncBoundsFromTick — здесь менять размер окна нельзя.
func (d *Dock) finishHide() {
	d.shown.Store(false)
	d.hoverIdx = -1
	base := d.cfg.IconSize
	for _, s := range d.items.slots {
		s.target = base
		s.size.Set([4]float32{base})
		s.bounce = 0
	}
	d.slide.Set([4]float32{0})
	d.ghost = nil
	d.hideOverlay()
	d.resetFilePreview()
	d.activatePending.Store(false)
	// Док спрятан и почти всё время лежит за краем — выгружаем рабочие
	// страницы из физической памяти, при следующем показе они вернутся.
	d.pf.TrimWorkingSet()
}

// appliedOrigin возвращает положение клиентской области окна в логических
// координатах рабочей области.
func (d *Dock) appliedOrigin() (ox, oy float32) {
	return float32(d.winX-d.work.Left) / d.scale, float32(d.winY-d.work.Top) / d.scale
}

// alignedTop выравнивает логическую координату по физическому пикселю тем
// же округлением, что и desiredBounds, чтобы локальные координаты совпали
// с appliedOrigin.
func (d *Dock) alignedTop(y float32) float32 {
	if d.scale <= 0 {
		return y
	}
	return float32(math.Round(float64(y)*float64(d.scale))) / d.scale
}

// insideBar сообщает, находится ли курсор над подложкой панели или над одной
// из иконок (в том числе увеличенной и выступающей за подложку).
func (d *Dock) insideBar(lay layout) bool {
	ox, oy := d.appliedOrigin()
	lx, ly := d.cursorX-ox, d.cursorY-oy
	if lx >= lay.barX-hoverMargin && lx <= lay.barX+lay.barW+hoverMargin &&
		ly >= lay.barY-hoverMargin && ly <= lay.barY+lay.barH+hoverMargin {
		return true
	}
	for _, ic := range lay.icons {
		if lx >= ic.x-hoverMargin && lx <= ic.x+ic.w+hoverMargin &&
			ly >= ic.y-hoverMargin && ly <= ic.y+ic.h+hoverMargin {
			return true
		}
	}
	return false
}

// iconAt возвращает индекс элемента под точкой (lx, ly) окна или -1.
// Иконки в потоке не перекрываются по вертикали; левая граница зоны
// наведения остаётся у панели, даже если увеличенная иконка выехала вправо.
func (d *Dock) iconAt(lay layout, lx, ly float32) int {
	if len(lay.icons) == 0 {
		return -1
	}
	m := d.metrics()
	for _, ic := range lay.icons {
		if lx < m.pad || lx > ic.x+ic.w || ly < ic.y || ly > ic.y+ic.h {
			continue
		}
		return ic.slot
	}
	return -1
}

// desiredBounds вычисляет, где и какого размера должно быть окно сейчас.
func (d *Dock) desiredBounds() bounds {
	lay := d.layout()
	slide := min(max(d.slide.Current()[0], 0), 1)
	originX := -(lay.winW + hideGap) * (1 - slide)
	originY := lay.winTopWork
	lx := math.Round(float64(originX) * float64(d.scale))
	ly := math.Round(float64(originY) * float64(d.scale))
	lw := math.Round(float64(lay.winW) * float64(d.scale))
	lh := math.Round(float64(lay.winH) * float64(d.scale))
	return bounds{
		x: d.work.Left + int(lx),
		y: d.work.Top + int(ly),
		w: max(1, int(lw)),
		h: max(1, int(lh)),
	}
}

// setBounds запоминает применённый прямоугольник и применяет его к окну.
func (d *Dock) setBounds(b bounds) {
	d.winX, d.winY, d.winW, d.winH = b.x, b.y, b.w, b.h
	if err := d.pf.SetClientRect(d.w.HWND(), b.x, b.y, b.w, b.h); err != nil {
		d.log.Error("окно дока", "err", err)
	}
}

// applyBoundsNow применяет желаемый прямоугольник окна немедленно. Вызывать
// только вне кадра fairy (из обработчиков событий, Start и flushBounds): смена
// размера окна запускает внутри fairy внеочередную отрисовку кадра, и вызов
// из frameTick привёл бы к вложенному кадру.
func (d *Dock) applyBoundsNow() {
	b := d.desiredBounds()
	if b == (bounds{d.winX, d.winY, d.winW, d.winH}) {
		return
	}
	d.setBounds(b)
}

// syncBoundsFromTick применяет изменение прямоугольника окна из frameTick.
// Перемещение окна без смены размера не запускает кадр fairy, поэтому его
// можно применять сразу. Смену размера делать из тика нельзя: WM_SIZE
// заставляет fairy синхронно отрисовать кадр, и frameTick вызвался бы повторно,
// пока ещё не завершился. Такую смену откладываем до конца кадра (PostQuiet).
func (d *Dock) syncBoundsFromTick() {
	b := d.desiredBounds()
	if b == (bounds{d.winX, d.winY, d.winW, d.winH}) {
		return
	}
	if b.w == d.winW && b.h == d.winH {
		d.winX, d.winY = b.x, b.y
		if err := d.pf.SetClientRect(d.w.HWND(), b.x, b.y, b.w, b.h); err != nil {
			d.log.Error("окно дока", "err", err)
		}
		return
	}
	if d.boundsPosted {
		return
	}
	d.boundsPosted = true
	d.w.PostQuiet(d.flushBounds)
}

// flushBounds выполняется на UI-потоке после окончания текущего кадра.
func (d *Dock) flushBounds() {
	d.boundsPosted = false
	d.applyBoundsNow()
}
