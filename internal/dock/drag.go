package dock

import (
	"log"
	"math"
	"path/filepath"
	"strings"

	"github.com/myparsleycat/fairy"

	"github.com/Gemorroj/FairyDock/internal/config"
)

// acceptDroppedFiles пропускает на док только .exe и .lnk: fairy покажет
// курсор «нельзя» и подсветит рамку, если среди файлов есть что-то другое.
func acceptDroppedFiles(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		if !config.Supported(p) {
			return false
		}
	}
	return true
}

// onFileDrop добавляет на док файлы, перетащенные из проводника. Позиция
// вставки зависит от того, на какую иконку (или между какими) их бросили.
func (d *Dock) onFileDrop(drop fairy.FileDrop) {
	if d.drag != nil {
		return
	}
	m := d.metrics()
	restTop, _ := restLayout(m)
	_, oy := d.appliedOrigin()
	workY := oy + drop.Y
	at := dropIndex(workY, restTop+m.pad, m.base, len(d.slots))

	added := 0
	for _, p := range drop.Paths {
		clean := filepath.Clean(strings.TrimSpace(p))
		if !config.Supported(clean) || !d.addItem(clean, at+added) {
			continue
		}
		added++
	}
	if added == 0 {
		return
	}
	d.fileDrag = false
	d.afterItemsChanged()
	if d.shown.Load() {
		d.ensureTicker()
	}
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
		d.drag.x, d.drag.y = wx, wy
		d.updateDragTarget()
		if d.debug {
			log.Printf("drag: движение ev=(%.1f,%.1f) work=(%.1f,%.1f) окно=(%d,%d %dx%d) цель=%d удаление=%v",
				ev.X, ev.Y, wx, wy, d.winX, d.winY, d.winW, d.winH, d.drag.target, d.drag.overRemove)
		}
		// Иконка следует за курсором и слот вставки может смениться — вид
		// нужно перестроить.
		return true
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
	if d.drag != nil || idx < 0 || idx >= len(d.slots) {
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
	d.drag = &dragState{
		idx:    idx,
		target: idx,
		x:      wx,
		y:      wy,
		offX:   wx - (ox + ic.x + ic.w/2),
		offY:   wy - (oy + ic.y + ic.h/2),
	}
	// Остальные иконки сразу возвращаем к базовому размеру: во время
	// перетаскивания раскладка считается по слотам, без увеличения.
	base := d.cfg.IconSize
	for _, s := range d.slots {
		s.target = base
		s.size.Set([4]float32{base})
	}
	d.hoverIdx = -1
	d.hideTimer = 0
	d.updateDragTarget()
	d.ensureTicker()
	// Окно занимает всю рабочую область. Это обработчик события, а не кадр
	// fairy, поэтому менять размер окна здесь безопасно.
	d.applyBoundsNow()
	d.w.Update()
	if d.debug {
		log.Printf("drag: старт idx=%d ev=(%.1f,%.1f) work=(%.1f,%.1f) окно=(%d,%d %dx%d) цель=%d удаление=%v",
			idx, ev.X, ev.Y, wx, wy, d.winX, d.winY, d.winW, d.winH, d.drag.target, d.drag.overRemove)
	}
	return true
}

// updateDragTarget пересчитывает позицию вставки и признак удаления по
// текущему положению курсора. Возвращает true, если они изменились.
func (d *Dock) updateDragTarget() bool {
	dr := d.drag
	m := d.metrics()
	restTop, restBottom := restLayout(m)
	n := len(d.slots)

	oldTarget, oldOver := dr.target, dr.overRemove
	// Удаление — курсор ушёл правее панели или выше/ниже неё с запасом.
	over := dr.x > m.base+2*m.pad+removeMargin ||
		dr.y < restTop-removeMargin || dr.y > restBottom+removeMargin
	// Позиция вставки — слот, центр которого ближе всего к курсору.
	target := int(math.Round(float64((dr.y-(restTop+m.pad))/m.base - 0.5)))
	target = min(max(target, 0), max(n-1, 0))
	dr.target = target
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
	dr.x, dr.y = wx, wy
	d.updateDragTarget()
	canceled := ev.Canceled
	overRemove, target, idx := dr.overRemove, dr.target, dr.idx
	if d.debug {
		log.Printf("drag: конец ev=(%.1f,%.1f) work=(%.1f,%.1f) окно=(%d,%d %dx%d) idx=%d цель=%d удаление=%v отмена=%v",
			ev.X, ev.Y, wx, wy, d.winX, d.winY, d.winW, d.winH, idx, target, overRemove, canceled)
	}

	d.drag = nil
	d.hideTimer = 0
	if !canceled {
		switch {
		case overRemove:
			if d.removeSlot(idx) {
				d.saveConfig()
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
	d.w.Update()
	return true
}
