package dock

import (
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/myparsleycat/fairy"
)

// fileDropState — предпросмотр вставки файлов из проводника.
type fileDropState struct {
	active  bool      // файлы сейчас над окном
	preview bool      // показан или схлопывается промежуток
	target  int       // позиция вставки (0..len(slots))
	count   int       // сколько файлов тащат
	gap     float32   // текущая высота промежутка
	ys      []float32 // сглаженные Y иконок в координатах рабочей области
}

// acceptDroppedFiles принимает любые перетащенные файлы.
func acceptDroppedFiles(paths []string) bool {
	return len(paths) > 0
}

// syncFileDrag начинает показ промежутка под вставляемые файлы и сообщает,
// что файлы всё ещё над окном. Вызывается из View по Cx.FileDrag.
func (d *Dock) syncFileDrag(active bool, count int) {
	if active {
		if !d.file.preview {
			lay := d.layout()
			_, oy := d.appliedOrigin()
			d.file.ys = make([]float32, len(d.items.slots))
			for i, ic := range lay.icons {
				d.file.ys[i] = oy + ic.y
			}
			d.file.gap = 0
			d.file.target = 0
			d.file.preview = true
		}
		if x, y, ok := d.cursorWork(); ok {
			d.cursorX, d.cursorY = x, y
		}
		d.file.count = max(count, 1)
		d.file.active = true
		d.file.target = d.dropTargetAtY(d.cursorY)
		d.ensureTicker()
		return
	}
	d.file.active = false
}

// dropTargetAtY возвращает позицию вставки файлов (0..n) по координате y:
// перед первой иконкой, центр которой ниже курсора.
func (d *Dock) dropTargetAtY(y float32) int {
	n := len(d.items.slots)
	if n == 0 || len(d.file.ys) != n {
		return min(max(d.file.target, 0), n)
	}
	m := d.metrics()
	count := 0
	for j, s := range d.items.slots {
		sz := clampSize(s.size.Current()[0], m.base, m.zoom)
		if d.file.ys[j]+sz/2 < y {
			count++
		}
	}
	return min(max(count, 0), n)
}

// resetFilePreview убирает промежуток сразу после успешного добавления.
func (d *Dock) resetFilePreview() {
	d.file.active = false
	d.file.preview = false
	d.file.target = 0
	d.file.count = 0
	d.file.gap = 0
	d.file.ys = nil
}

// stepFilePreview плавно открывает/схлопывает промежуток под вставляемые
// файлы и подтягивает к нему иконки. Возвращает true, если что-то изменилось.
func (d *Dock) stepFilePreview(dt float32) bool {
	if !d.file.preview || d.drag != nil {
		return false
	}
	changed := false
	if d.file.active {
		if t := d.dropTargetAtY(d.cursorY); t != d.file.target {
			d.file.target = t
			changed = true
		}
	}
	m := d.metrics()
	restTop, _ := restLayout(m)
	targetGap := float32(0)
	if d.file.active {
		targetGap = float32(max(d.file.count, 1)) * m.pitch()
	}
	k := 1 - float32(math.Exp(-float64(dt)/0.055))
	if v, ch := approach(d.file.gap, targetGap, k); ch {
		d.file.gap = v
		changed = true
	}
	n := len(d.items.slots)
	sizes, _ := d.slotSizes(m)
	targetYs := arrangeIcons(m, restTop, sizes, d.file.gap, d.file.target, -1).tops
	if len(d.file.ys) != n {
		d.file.ys = append([]float32(nil), targetYs...)
		changed = true
	} else if smoothPositions(d.file.ys, targetYs, -1, k) {
		changed = true
	}
	if !d.file.active && d.file.gap == 0 && slices.Equal(d.file.ys, targetYs) {
		d.file.preview = false
		d.file.target = 0
		d.file.count = 0
		d.file.ys = nil
		changed = true
	}
	return changed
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
	at := dropIndex(workY, restContentTop(m, restTop), m.base, m.spacing, len(d.items.slots))
	if d.file.preview && len(d.file.ys) == len(d.items.slots) {
		if _, y, ok := d.cursorWork(); ok {
			workY = y
		}
		at = d.dropTargetAtY(workY)
	}

	added := 0
	for _, p := range drop.Paths {
		clean := filepath.Clean(strings.TrimSpace(p))
		if !d.addItem(clean, at+added) {
			continue
		}
		added++
	}
	if added == 0 {
		return
	}
	d.resetFilePreview()
	d.afterItemsChanged()
	if d.shown.Load() {
		d.ensureTicker()
	}
}
