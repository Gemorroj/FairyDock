package dock

import (
	"strings"

	"github.com/myparsleycat/fairy"
)

// placedIcon — иконка на экране. Координаты локальные (окно), а при
// перетаскивании — координаты рабочей области (окно занимает её целиком).
type placedIcon struct {
	slot       int
	x, y, w, h float32
	floating   bool // иконка перетаскивается и следует за курсором
}

// placedBox — прямоугольник служебного элемента на экране.
type placedBox struct{ x, y, w, h float32 }

// placedLabel — плашка с названием наведённой иконки.
type placedLabel struct {
	text       string
	x, y, w, h float32
}

// layout — всё, что нужно для отрисовки дока и проверки попадания курсора.
type layout struct {
	barX, barY, barW, barH float32
	icons                  []placedIcon // всегда по одной на слот, в порядке слотов
	placeholder            *placedBox   // слот для вставки перетаскиваемой иконки
	label                  *placedLabel
	dropLine               *placedBox // линия вставки при перетаскивании файлов

	winTopWork float32 // верх окна в координатах рабочей области (обычный режим)
	winW, winH float32 // нужный размер клиентской области окна, логические px
	dragging   bool
}

// layout вычисляет текущую раскладку дока: панель, иконки, подпись и
// служебные элементы перетаскивания.
//
// Ширина подложки фиксированная, высота растёт и сжимается вместе с
// иконками симметрично относительно центра. Окно по вертикали неподвижно
// (запас verticalOverflowMargin), а по ширине прозрачно расширяется вправо
// под вылезающие иконки и подпись.
func (d *Dock) layout() layout {
	m := d.metrics()
	restTop, restBottom := restLayout(m)
	if d.drag != nil {
		return d.dragLayout(m, restTop, restBottom)
	}

	base := m.base
	sizes := make([]float32, len(d.items.slots))
	for i, s := range d.items.slots {
		sizes[i] = clampSize(s.size.Current()[0], base, m.zoom)
	}
	fl := flowLayout(m, restTop, sizes)

	// Ширина подложки фиксированная, высота меняется синхронно с иконками
	// (fl.barH). Подложка растёт симметрично относительно своего центра,
	// поэтому при движении курсора по средним иконкам её центр и высота
	// остаются ровными без вертикального дрожания. Окно по вертикали
	// неподвижно, по ширине расширяется вправо под иконки и подпись.
	panelW := m.base + 2*m.pad
	panelH := float32(max(len(sizes), 1))*m.base + 2*m.pad
	margin := verticalOverflowMargin(m)
	lay := layout{
		barX:       0,
		barY:       margin - (fl.barH-panelH)/2,
		barW:       panelW,
		barH:       fl.barH,
		winTopWork: restTop - margin,
		winW:       max(fl.barW, panelW),
		winH:       panelH + 2*margin,
	}
	lay.icons = make([]placedIcon, len(sizes))
	for i, sz := range sizes {
		lay.icons[i] = placedIcon{
			slot: i,
			x:    m.pad + bounceOffset(d.items.slots[i].bounce),
			y:    margin + fl.barTop + fl.relTops[i] - restTop,
			w:    sz,
			h:    sz,
		}
		if r := lay.icons[i].x + lay.icons[i].w + m.pad; r > lay.winW {
			lay.winW = r
		}
	}

	if d.hoverIdx >= 0 && d.hoverIdx < len(d.items.slots) {
		title := d.items.slots[d.hoverIdx].item.DisplayTitle()
		lw := labelWidth(title)
		ic := lay.icons[d.hoverIdx]
		lx := max(panelW, ic.x+ic.w) + labelGap
		ly := min(max(ic.y+ic.h/2-labelHeight/2, 2), max(lay.winH-labelHeight-2, 2))
		lay.label = &placedLabel{text: title, x: lx, y: ly, w: lw, h: labelHeight}
		lay.winW = max(lay.winW, lx+lw+labelRight)
	}

	// При перетаскивании файлов из проводника показываем, между какими
	// иконками они окажутся.
	if d.fileDrag && d.insideBar(lay) {
		topIdx := dropIndex(d.cursorY, restTop+m.pad, base, len(d.items.slots))
		var y float32
		switch n := len(lay.icons); {
		case n == 0:
			y = lay.barY + m.pad
		case topIdx <= 0:
			y = lay.icons[0].y
		case topIdx >= n:
			y = lay.icons[n-1].y + lay.icons[n-1].h
		default:
			y = (lay.icons[topIdx-1].y + lay.icons[topIdx-1].h + lay.icons[topIdx].y) / 2
		}
		lay.dropLine = &placedBox{x: 4, y: y - 1.5, w: lay.barW - 8, h: 3}
	}
	return lay
}

// dragLayout раскладывает док при перетаскивании иконки (координаты рабочей
// области: окно занимает её целиком). Перетаскиваемая иконка остаётся в
// lay.icons на своём месте (fairy шлёт DragMove/DragEnd тому же элементу), но
// рисуется под курсором; остальные сдвигаются, освобождая слот вставки или
// удаления.
func (d *Dock) dragLayout(m metrics, restTop, restBottom float32) layout {
	dr := d.drag
	n := len(d.items.slots)
	barW := m.base + 2*m.pad
	// Подложка не меняет высоту, пока иконку тащат (даже над зоной удаления).
	barH := float32(max(n, 1))*m.base + 2*m.pad
	barTop := (restTop+restBottom)/2 - barH/2

	lay := layout{
		barX:       0,
		barY:       barTop,
		barW:       barW,
		barH:       barH,
		winTopWork: 0,
		winW:       m.workW,
		winH:       m.workH,
		dragging:   true,
		icons:      make([]placedIcon, n),
	}

	floatingSize := dr.size
	if floatingSize < m.base {
		floatingSize = m.base
	}
	centerX := dr.x - dr.offX
	centerY := dr.y - dr.offY
	for j := range d.items.slots {
		if j == dr.idx {
			lay.icons[j] = placedIcon{
				slot:     j,
				floating: true,
				x:        centerX - floatingSize/2,
				y:        centerY - floatingSize/2,
				w:        floatingSize,
				h:        floatingSize,
			}
			continue
		}
		rank := j
		if j > dr.idx {
			rank = j - 1
		}
		slotPos := rank
		if !dr.overRemove && rank >= dr.target {
			slotPos = rank + 1
		}
		lay.icons[j] = placedIcon{
			slot: j,
			x:    m.pad,
			y:    barTop + m.pad + float32(slotPos)*m.base,
			w:    m.base,
			h:    m.base,
		}
	}
	if !dr.overRemove && n > 0 {
		lay.placeholder = &placedBox{
			x: m.pad,
			y: barTop + m.pad + float32(dr.target)*m.base,
			w: m.base,
			h: m.base,
		}
	}

	// Подпись перетаскиваемой иконки следует за ней.
	if dr.idx >= 0 && dr.idx < n {
		title := d.items.slots[dr.idx].item.DisplayTitle()
		lw := labelWidth(title)
		lx := centerX + floatingSize/2 + labelGap
		ly := centerY - labelHeight/2
		if lx+lw+labelRight > m.workW {
			lx = max(2, m.workW-lw-labelRight)
		}
		ly = min(max(ly, 2), max(m.workH-labelHeight-2, 2))
		lay.label = &placedLabel{text: title, x: lx, y: ly, w: lw, h: labelHeight}
	}
	return lay
}

// View строит дерево элементов fairy. Порядок и число детей корня постоянны
// при неизменном списке элементов (бар, placeholder, иконки, drop-line, label):
// ненужное скрывается через Hidden, чтобы сохранить идентичность элементов.
func (d *Dock) View(cx *fairy.Cx) *fairy.El {
	// fairy сообщает о перетаскивании файлов только во время сборки вида;
	// сохраняем флаг, чтобы frameTick не прятал док под перетаскиванием.
	d.fileDrag = len(cx.FileDrag()) > 0

	lay := d.layout()
	root := fairy.Box().Key("dock").WFull().HFull()

	// Панель — простое тёмное полупрозрачное стекло со скруглением. Она же
	// цель для файлов и меню.
	bar := fairy.Box().
		Key("bar").
		Left(lay.barX).Top(lay.barY).Size(lay.barW, lay.barH).
		Radius(barRadius).
		Fill(fairy.RGBA(22, 24, 30, 0.76)).
		Border(1, fairy.RGBA(255, 255, 255, 0.12)).
		DropFill(fairy.RGBA(255, 255, 255, 0.10)).
		DropBorder(fairy.RGBA(120, 180, 255, 0.95)).
		AcceptFiles(acceptDroppedFiles).
		OnFileDrop(d.onFileDrop).
		OnRightClick(d.onRightClick)
	if lay.dragging && d.drag != nil && d.drag.overRemove {
		// Курсор в зоне удаления — подсвечиваем панель красной рамкой.
		bar.Border(1, fairy.RGBA(235, 90, 90, 0.9))
	}
	root.Child(bar)

	// Слот для вставки перетаскиваемой иконки.
	ph := lay.placeholder
	if ph == nil {
		ph = &placedBox{}
	}
	root.Child(fairy.Box().
		Key("placeholder").
		Left(ph.x).Top(ph.y).Size(ph.w, ph.h).
		Hidden(lay.placeholder == nil).
		Radius(ph.w*0.22).
		Fill(fairy.RGBA(255, 255, 255, 0.08)).
		Border(1.5, fairy.RGBA(255, 255, 255, 0.45)).
		BorderDashed())

	for _, ic := range lay.icons {
		root.Child(d.iconElement(ic))
	}

	// Линия вставки при перетаскивании файлов из проводника.
	dl := lay.dropLine
	if dl == nil {
		dl = &placedBox{}
	}
	root.Child(fairy.Box().
		Key("drop-line").
		Left(dl.x).Top(dl.y).Size(dl.w, dl.h).
		Hidden(lay.dropLine == nil).
		Radius(1.5).
		Fill(fairy.RGBA(120, 180, 255, 0.95)))

	// Подпись наведённой иконки.
	lb := lay.label
	if lb == nil {
		lb = &placedLabel{}
	}
	root.Child(fairy.Box(
		fairy.Text(lb.text).
			Font(labelFontName).FontSize(labelFont).NoWrap().Ellipsis().
			Color(fairy.RGBA(255, 255, 255, 0.96)),
	).
		Key("label").
		Left(lb.x).Top(lb.y).Size(lb.w, lb.h).
		Hidden(lay.label == nil).
		PadXY(labelPadX, 0).Center().
		Radius(7).
		Fill(fairy.RGBA(52, 56, 68, 0.95)))

	return root
}

// iconElement строит элемент одной иконки дока.
func (d *Dock) iconElement(ic placedIcon) *fairy.El {
	idx := ic.slot
	s := d.items.slots[idx]
	box := fairy.Box(d.iconContent(s, ic.w)).
		Key("icon:"+iconKey(s.item.Path)).
		Left(ic.x).Top(ic.y).Size(ic.w, ic.h).
		PressScale(0.95).
		OnClick(func() { d.launch(idx) }).
		OnDrag(func(ev fairy.DragEvent) bool { return d.onIconDrag(idx, ev) }).
		OnRightClick(d.onRightClick).
		// Иконки перекрывают панель, поэтому drop нужен и на них.
		OnFileDrop(d.onFileDrop).
		AcceptFiles(acceptDroppedFiles).
		DropBorder(fairy.RGBA(120, 180, 255, 0.95))
	if ic.floating {
		// Перетаскиваемая иконка чуть прозрачна, а в зоне удаления — сильнее.
		opacity := float32(0.9)
		if d.drag != nil && d.drag.overRemove {
			opacity = 0.45
		}
		box.Opacity(opacity)
	}
	return box
}

// iconContent возвращает содержимое иконки: картинку или заглушку с первой
// буквой названия, пока значок извлекается (или если извлечь его не удалось).
func (d *Dock) iconContent(s *slot, size float32) *fairy.El {
	if s.icon != nil {
		return fairy.ImageEl(s.icon).WFull().HFull().Fit(fairy.FitContain)
	}
	title := s.item.DisplayTitle()
	letter := "?"
	if r := []rune(title); len(r) > 0 {
		letter = strings.ToUpper(string(r[0]))
	}
	return fairy.Box(
		fairy.Text(letter).FontSize(size*0.42).Bold().Color(fairy.RGBA(255, 255, 255, 0.92)),
	).WFull().HFull().Center().Radius(size*0.22).
		Fill(fairy.RGBA(96, 116, 156, 0.85)).
		Border(1, fairy.RGBA(255, 255, 255, 0.25))
}
