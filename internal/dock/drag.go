package dock

import (
	"log"
	"math"

	"github.com/myparsleycat/fairy"
)

// cursorWork возвращает курсор в логических координатах рабочей области.
func (d *Dock) cursorWork() (float32, float32, bool) {
	x, y, ok := d.pf.CursorPos()
	if !ok {
		return 0, 0, false
	}
	return float32(x-d.work.Left) / d.scale, float32(y-d.work.Top) / d.scale, true
}

// onIconDrag обрабатывает перетаскивание иконки: внутри панели — перестановка,
// за пределы панели — удаление.
func (d *Dock) onIconDrag(idx int, ev fairy.DragEvent) bool {
	switch ev.Phase {
	case fairy.DragStart:
		return d.startDrag(idx, ev)
	case fairy.DragMove:
		if d.drag == nil {
			return false
		}
		wx, wy := d.toWork(ev.X, ev.Y)
		if x, y, ok := d.cursorWork(); ok {
			wx, wy = x, y
		}
		d.drag.x, d.drag.y = wx, wy
		d.updateDragTarget()
		d.dragMoved = true
		if d.debug {
			log.Printf("drag: движение ev=(%.1f,%.1f) work=(%.1f,%.1f) окно=(%d,%d %dx%d) цель=%d удаление=%v",
				ev.X, ev.Y, wx, wy, d.winX, d.winY, d.winW, d.winH, d.drag.target, d.drag.overRemove)
		}
		// Отрисовка идёт по кадру в frameTick, чтобы несколько событий мыши
		// не перерисовывали окна несколько раз между кадрами.
		return false
	case fairy.DragEnd:
		return d.endDrag(ev)
	}
	return false
}

// toWork переводит координаты события (логические пиксели окна) в логические
// координаты рабочей области по применённому положению окна.
func (d *Dock) toWork(x, y float32) (float32, float32) {
	ox, oy := d.appliedOrigin()
	return ox + x, oy + y
}

// startDrag начинает перетаскивание иконки idx.
func (d *Dock) startDrag(idx int, ev fairy.DragEvent) bool {
	if d.drag != nil || idx < 0 || idx >= len(d.items.slots) {
		return false
	}
	wx, wy := d.toWork(ev.X, ev.Y)
	ox, oy := d.appliedOrigin()
	lay := d.layout()
	var ic *placedIcon
	for i := range lay.icons {
		if lay.icons[i].slot == idx {
			ic = &lay.icons[i]
			break
		}
	}
	if ic == nil {
		return false
	}
	// Центр иконки переводим из локальных координат окна в координаты рабочей
	// области (как и wx, wy): позже окно займёт всю рабочую область, а иконка
	// должна остаться под курсором на том же месте.
	size := clampSize(ic.w, d.cfg.IconSize, d.cfg.ZoomSize)
	dr := &dragState{
		idx:    idx,
		target: idx,
		x:      wx,
		y:      wy,
		offX:   wx - (ox + ic.x + ic.w/2),
		offY:   wy - (oy + ic.y + ic.h/2),
		size:   size,
		ys:     make([]float32, len(d.items.slots)),
		gap:    size,
		slideW: float32(d.winW) / d.scale,
	}
	for j := range d.items.slots {
		if j != idx && j < len(lay.icons) {
			dr.ys[j] = oy + lay.icons[j].y
		}
	}
	d.ghost = nil
	d.drag = dr
	d.dragMoved = false
	d.hoverIdx = -1
	d.hideTimer = 0
	if d.slideTarget <= 0 {
		d.slideTarget = 1
		d.slide.Step([4]float32{1}, slideMotion, 0)
	}
	d.updateDragTarget()
	d.ensureTicker()
	d.applyBoundsNow()
	d.showOverlay()
	d.w.Update()
	if d.debug {
		log.Printf("drag: старт idx=%d ev=(%.1f,%.1f) work=(%.1f,%.1f) окно=(%d,%d %dx%d) цель=%d удаление=%v",
			idx, ev.X, ev.Y, wx, wy, d.winX, d.winY, d.winW, d.winH, d.drag.target, d.drag.overRemove)
	}
	return true
}

// stepDrag плавно подтягивает иконки к их целевым позициям при
// перетаскивании и анимирует высоту промежутка под перетаскиваемую иконку.
// Возвращает true, если что-то ещё движется.
func (d *Dock) stepDrag(dt float32) bool {
	dr := d.drag
	if dr == nil {
		return false
	}
	m := d.metrics()
	restTop, restBottom := restLayout(m)
	k := 1 - float32(math.Exp(-float64(dt)/0.07))
	changed := d.updateDragTarget()

	// Пока иконка на панели, промежуток равен её размеру — подложка не
	// меняется; при уводе в зону удаления промежуток плавно схлопывается.
	targetGap := dr.size
	if dr.overRemove {
		targetGap = 0
	}
	if v, ch := approach(dr.gap, targetGap, k); ch {
		dr.gap = v
		changed = true
	}

	_, _, targets := d.dragTargets(m, dr, restTop, restBottom)
	if smoothPositions(dr.ys, targets, dr.idx, k) {
		changed = true
	}
	return changed
}

// updateDragZoom задаёт целевые размеры иконок при перетаскивании: они
// увеличиваются вокруг перетаскиваемой иконки, а в зоне удаления плавно
// уменьшаются до базового размера. Размер самой перетаскиваемой иконки
// остаётся равен её размеру при захвате.
func (d *Dock) updateDragZoom() {
	dr := d.drag
	if dr == nil {
		return
	}
	m := d.metrics()
	restTop, _ := restLayout(m)
	if dr.overRemove {
		for _, s := range d.items.slots {
			s.target = m.base
		}
		return
	}
	for i, s := range d.items.slots {
		if i == dr.idx {
			s.target = dr.size
			continue
		}
		s.target = zoomTarget(m, restTop, dr.y, i)
	}
}

// updateDragTarget пересчитывает позицию вставки и признак удаления по
// положению перетаскиваемой иконки. Возвращает true, если они изменились.
func (d *Dock) updateDragTarget() bool {
	dr := d.drag
	m := d.metrics()
	restTop, restBottom := restLayout(m)
	n := len(d.items.slots)

	oldTarget, oldOver := dr.target, dr.overRemove
	centerX := dr.x - dr.offX
	centerY := dr.y - dr.offY

	// Границы панели с учётом её текущей высоты: увеличенные иконки
	// расширяют подложку, поэтому зона удаления считается от неё, а не от
	// высоты в покое.
	total := dr.gap
	for j, s := range d.items.slots {
		if j != dr.idx {
			total += clampSize(s.size.Current()[0], m.base, m.zoom)
		}
	}
	panelH := max(total+2*m.pad, m.base+2*m.pad)
	center := (restTop + restBottom) / 2
	barTop := center - panelH/2
	barRight := m.base + 2*m.pad
	// Удаление — центр иконки ушёл правее панели или выше/ниже неё с
	// запасом.
	over := centerX > barRight+removeMargin ||
		centerY < barTop-removeMargin || centerY > barTop+panelH+removeMargin
	if !over {
		// Позиция вставки — число остальных иконок, чьи центры выше центра
		// перетаскиваемой иконки. В момент захвата это ровно её текущий слот,
		// поэтому панель не перестраивается скачком.
		count := 0
		for j, s := range d.items.slots {
			if j == dr.idx {
				continue
			}
			sz := clampSize(s.size.Current()[0], m.base, m.zoom)
			y := float32(0)
			if j < len(dr.ys) {
				y = dr.ys[j]
			}
			if y+sz/2 < centerY {
				count++
			}
		}
		dr.target = min(max(count, 0), max(n-1, 0))
	}
	dr.overRemove = over
	return oldTarget != dr.target || oldOver != dr.overRemove
}

// endDrag завершает перетаскивание: удаляет элемент, если курсор был в зоне
// удаления, переставляет его или оставляет всё как было (Escape — Canceled).
func (d *Dock) endDrag(ev fairy.DragEvent) bool {
	dr := d.drag
	if dr == nil {
		return false
	}
	wx, wy := d.toWork(ev.X, ev.Y)
	if x, y, ok := d.cursorWork(); ok {
		wx, wy = x, y
	}
	dr.x, dr.y = wx, wy
	d.updateDragTarget()
	canceled := ev.Canceled
	overRemove, target, idx := dr.overRemove, dr.target, dr.idx
	if d.debug {
		log.Printf("drag: конец ev=(%.1f,%.1f) work=(%.1f,%.1f) окно=(%d,%d %dx%d) idx=%d цель=%d удаление=%v отмена=%v",
			ev.X, ev.Y, wx, wy, d.winX, d.winY, d.winW, d.winH, idx, target, overRemove, canceled)
	}

	var ghost *ghostState
	if !canceled && overRemove && idx >= 0 && idx < len(d.items.slots) {
		if icon := d.items.slots[idx].icon; icon != nil {
			ghost = &ghostState{
				icon: icon,
				x:    dr.x - dr.offX,
				y:    dr.y - dr.offY,
				size: dr.size,
				time: ghostDuration,
			}
		}
	}
	d.drag = nil
	d.dragMoved = false
	d.hideTimer = 0
	if !canceled {
		switch {
		case overRemove:
			if d.removeSlot(idx) {
				d.saveConfig()
				d.ghost = ghost
			}
		case target != idx:
			d.moveSlot(idx, target)
			d.saveConfig()
		}
	}
	d.updateZone()
	d.hoverIdx = -1
	// Возвращаем компактное окно; дальше frameTick сам пересчитает наведение.
	d.applyBoundsNow()
	if d.ghost != nil {
		d.ensureTicker()
		d.updateOverlay()
	} else {
		d.hideOverlay()
	}
	d.w.Update()
	return true
}
