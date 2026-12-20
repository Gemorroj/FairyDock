package dock

import (
	"strings"

	"github.com/myparsleycat/fairy"

	"github.com/Gemorroj/FairyDock/internal/config"
)

// pressScale — насколько иконка уменьшается при нажатии.
const pressScale = 0.95

// dockColors — цвета подложки, подписи и заглушек для текущей темы.
type dockColors struct {
	bar, barBorder, dropFill             fairy.Color
	labelFill, labelBorder, labelText    fairy.Color
	letterFill, letterBorder, letterText fairy.Color
}

func (d *Dock) colors() dockColors {
	if d.cfg.Theme == config.ThemeLight {
		return dockColors{
			bar:          fairy.RGBA(244, 246, 250, 0.86),
			barBorder:    fairy.RGBA(25, 32, 48, 0.22),
			dropFill:     fairy.RGBA(0, 0, 0, 0.06),
			labelFill:    fairy.RGBA(255, 255, 255, 0.96),
			labelBorder:  fairy.RGBA(25, 32, 48, 0.18),
			labelText:    fairy.RGBA(18, 22, 30, 0.96),
			letterFill:   fairy.RGBA(176, 190, 214, 0.90),
			letterBorder: fairy.RGBA(25, 32, 48, 0.18),
			letterText:   fairy.RGBA(18, 22, 30, 0.90),
		}
	}
	return dockColors{
		bar:          fairy.RGBA(22, 24, 30, 0.76),
		barBorder:    fairy.RGBA(255, 255, 255, 0.12),
		dropFill:     fairy.RGBA(255, 255, 255, 0.10),
		labelFill:    fairy.RGBA(52, 56, 68, 0.95),
		labelBorder:  fairy.Transparent,
		labelText:    fairy.RGBA(255, 255, 255, 0.96),
		letterFill:   fairy.RGBA(96, 116, 156, 0.85),
		letterBorder: fairy.RGBA(255, 255, 255, 0.25),
		letterText:   fairy.RGBA(255, 255, 255, 0.92),
	}
}

// placedIcon — иконка на экране. Координаты локальные (окно), а при
// перетаскивании — координаты рабочей области (окно занимает её целиком).
type placedIcon struct {
	slot       int
	x, y, w, h float32
	floating   bool // иконка перетаскивается и следует за курсором
}

// placedLabel — плашка с названием наведённой иконки.
type placedLabel struct {
	text       string
	x, y, w, h float32
}

// placedShard — один осколок иконки при удалении элемента.
type placedShard struct {
	x, y, w, h float32
	imgX, imgY float32 // смещение полной картинки внутри осколка
	imgW, imgH float32 // размер полной картинки
	rotation   float32
	opacity    float32
}

// placedGhost — разлетающиеся осколки удалённой иконки.
type placedGhost struct {
	icon   *fairy.Image
	shards []placedShard
}

// layout — всё, что нужно для отрисовки дока и проверки попадания курсора.
type layout struct {
	barX, barY, barW, barH float32
	icons                  []placedIcon // всегда по одной на слот, в порядке слотов
	label                  *placedLabel

	winTopWork float32 // верх окна в координатах рабочей области (обычный режим)
	winW, winH float32 // нужный размер клиентской области окна, логические px
}

// layout вычисляет текущую раскладку дока: панель, иконки и подпись.
//
// Ширина подложки фиксированная, высота — стек иконок в покое плюс
// постоянный половинный резерв под увеличение (zoomReserve). При увеличении
// иконки чуть выступают за неё сверху/снизу и сильнее вправо, как в
// RocketDock. Окно по вертикали неподвижно (прозрачный запас
// zoomOverflowMargin), а по ширине прозрачно расширяется вправо под
// вылезающие иконки и подпись.
func (d *Dock) layout() layout {
	m := d.metrics()
	restTop, restBottom := restLayout(m)
	if d.drag != nil {
		return d.dockDragLayout(m, restTop)
	}

	base := m.base
	sizes, maxSz := d.slotSizes(m)

	// Обычное наведение и вставка файлов отличаются только промежутком.
	var gap float32
	var target int
	filePreview := d.file.preview || d.file.active
	if filePreview {
		gap, target = d.file.gap, d.file.target
	}
	pl := arrangeIcons(m, restTop, sizes, gap, target, -1)
	barTopW, barH, iconY := pl.barTop, pl.barH, pl.tops
	if filePreview && len(d.file.ys) == len(sizes) {
		iconY = d.file.ys
	}

	// Ширина подложки фиксированная, высота постоянная (barH меняется только
	// под временный промежуток file drop). Окно по вертикали неподвижно, по
	// ширине расширяется вправо под иконки и подпись.
	panelW := base + 2*m.pad
	margin := layoutMargin(m, restTop, restBottom, barTopW, barH)
	// Верх окна выравниваем по физическому пикселю заранее: те же координаты
	// увидит appliedOrigin, поэтому локальные Y иконок и drag не разойдутся
	// с окном на долю пикселя.
	winTopWork := d.alignedTop(restTop - margin)
	lay := layout{
		barX:       0,
		barY:       barTopW - winTopWork,
		barW:       panelW,
		barH:       barH,
		winTopWork: winTopWork,
		winW:       max(maxSz+2*m.pad, panelW),
		winH:       panelHeight(m) + 2*margin,
	}
	lay.icons = make([]placedIcon, len(sizes))
	for i, sz := range sizes {
		lay.icons[i] = placedIcon{
			slot: i,
			x:    m.pad + iconShiftX(m, sz) + bounceOffset(d.items.slots[i].bounce),
			y:    iconY[i] - lay.winTopWork,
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
	return lay
}

// slotSizes возвращает ограниченные текущие размеры иконок и максимальный из них.
func (d *Dock) slotSizes(m metrics) (sizes []float32, maxSz float32) {
	sizes = make([]float32, len(d.items.slots))
	maxSz = m.base
	for i, s := range d.items.slots {
		sizes[i] = clampSize(s.size.Current()[0], m.base, m.zoom)
		maxSz = max(maxSz, sizes[i])
	}
	return sizes, maxSz
}

// layoutMargin — вертикальный запас окна: постоянный выступ увеличенного
// стека за подложку (zoomOverflowMargin) и временный промежуток file drop.
func layoutMargin(m metrics, restTop, restBottom, barTop, barH float32) float32 {
	baseMargin := max(m.pad, zoomOverflowMargin(m))
	margin := baseMargin
	if need := restTop - barTop + baseMargin; need > margin {
		margin = need
	}
	if need := barTop + barH - restBottom + baseMargin; need > margin {
		margin = need
	}
	return margin
}

// dockDragLayout раскладывает основной компактный док при перетаскивании
// иконки. Окно остаётся обычного размера (без рывка), перетаскиваемая иконка
// остаётся в дереве для fairy, но рисуется в отдельном окне-оверлее.
func (d *Dock) dockDragLayout(m metrics, restTop float32) layout {
	dr := d.drag
	n := len(d.items.slots)
	barW := m.base + 2*m.pad
	barTopW, barH, _ := d.dragTargets(m, dr, restTop)
	restBottom := restTop + panelHeight(m)

	margin := layoutMargin(m, restTop, restBottom, barTopW, barH)
	winTopWork := d.alignedTop(restTop - margin)
	sizes, maxSz := d.slotSizes(m)
	winW := max(maxSz+2*m.pad, barW)
	if dr.slideW > winW {
		winW = dr.slideW
	}
	lay := layout{
		barX:       0,
		barY:       barTopW - winTopWork,
		barW:       barW,
		barH:       barH,
		winTopWork: winTopWork,
		winW:       winW,
		winH:       panelHeight(m) + 2*margin,
		icons:      make([]placedIcon, n),
	}

	for j, s := range d.items.slots {
		if j == dr.idx {
			// Элемент остаётся в дереве, чтобы fairy не потерял DragMove/DragEnd;
			// визуально его рисует оверлей (пока он готовится — основное окно).
			ic := floatingIcon(m, dr)
			ic.y -= winTopWork
			lay.icons[j] = ic
			continue
		}
		sz := sizes[j]
		y := float32(0)
		if j < len(dr.ys) {
			y = dr.ys[j] - winTopWork
		}
		x := m.pad + iconShiftX(m, sz) + bounceOffset(s.bounce)
		lay.icons[j] = placedIcon{
			slot: j,
			x:    x,
			y:    y,
			w:    sz,
			h:    sz,
		}
		if r := x + sz + m.pad; r > lay.winW {
			lay.winW = r
		}
	}
	return lay
}

// floatingIcon — геометрия перетаскиваемой иконки в координатах рабочей области.
func floatingIcon(m metrics, dr *dragState) placedIcon {
	size := max(dr.size, m.base)
	centerX := dr.x - dr.offX
	centerY := dr.y - dr.offY
	return placedIcon{
		slot:     dr.idx,
		floating: true,
		x:        centerX - size/2,
		y:        centerY - size/2,
		w:        size,
		h:        size,
	}
}

// dragLabel — подпись перетаскиваемой иконки в координатах рабочей области.
func (d *Dock) dragLabel(m metrics, dr *dragState, ic placedIcon) *placedLabel {
	if dr.idx < 0 || dr.idx >= len(d.items.slots) {
		return nil
	}
	title := d.items.slots[dr.idx].item.DisplayTitle()
	lw := labelWidth(title)
	barW := m.base + 2*m.pad
	slideX := -(dr.slideW + hideGap) * (1 - min(max(d.slide.Current()[0], 0), 1))
	lx := max(slideX+barW, ic.x+ic.w) + labelGap
	ly := ic.y + ic.h/2 - labelHeight/2
	if lx+lw+labelRight > m.workW {
		lx = max(2, m.workW-lw-labelRight)
	}
	ly = min(max(ly, 2), max(m.workH-labelHeight-2, 2))
	return &placedLabel{text: title, x: lx, y: ly, w: lw, h: labelHeight}
}

// dragTargets вычисляет высоту подложки, её верх и целевые Y иконок при
// перетаскивании. Между иконками оставляется промежуток высотой dr.gap в
// позиции dr.target; при удалении он плавно сжимается до нуля.
func (d *Dock) dragTargets(m metrics, dr *dragState, restTop float32) (barTop, barH float32, targetYs []float32) {
	sizes, _ := d.slotSizes(m)
	pl := arrangeIcons(m, restTop, sizes, dr.gap, dr.target, dr.idx)
	return pl.barTop, pl.barH, pl.tops
}

// View строит дерево элементов fairy. Порядок и число детей корня постоянны
// при неизменном списке элементов (бар, иконки, label): ненужное скрывается
// через Hidden, чтобы сохранить идентичность элементов.
func (d *Dock) View(cx *fairy.Cx) *fairy.El {
	// fairy сообщает о перетаскивании файлов только во время сборки вида;
	// сохраняем флаг и показываем промежуток под вставку.
	paths := cx.FileDrag()
	d.syncFileDrag(len(paths) > 0, len(paths))

	lay := d.layout()
	c := d.colors()
	// Принимаем файлы по всему окну, включая прозрачные поля вокруг подложки:
	// иначе над ними fairy не находит цель и показывает запрет.
	root := fairy.Box().
		Key("dock").
		WFull().
		HFull().
		AcceptFiles(acceptDroppedFiles).
		OnFileDrop(d.onFileDrop)

	// Панель — полупрозрачное стекло со скруглением. Она же цель для файлов и меню.
	bar := fairy.Box().
		Key("bar").
		Left(lay.barX).Top(lay.barY).Size(lay.barW, lay.barH).
		Radius(barRadius).
		Fill(c.bar).
		Border(1, c.barBorder).
		DropFill(c.dropFill).
		DropBorder(fairy.RGBA(120, 180, 255, 0.95)).
		AcceptFiles(acceptDroppedFiles).
		OnFileDrop(d.onFileDrop).
		OnRightClick(d.onRightClick)
	root.Child(bar)

	for _, ic := range lay.icons {
		root.Child(d.iconElement(ic))
	}

	// Подпись наведённой иконки.
	lb := lay.label
	if lb == nil {
		lb = &placedLabel{}
	}
	root.Child(fairy.Box(
		fairy.Text(lb.text).
			Font(labelFontName).FontSize(labelFont).NoWrap().Ellipsis().
			Color(c.labelText),
	).
		Key("label").
		Left(lb.x).Top(lb.y).Size(lb.w, lb.h).
		Hidden(lay.label == nil).
		PadXY(labelPadX, 0).Center().
		Radius(7).
		Border(1, c.labelBorder).
		Fill(c.labelFill))

	return root
}

// iconElement строит элемент одной иконки дока.
func (d *Dock) iconElement(ic placedIcon) *fairy.El {
	idx := ic.slot
	s := d.items.slots[idx]
	box := fairy.Box(d.iconContent(s, ic.w)).
		Key("icon:"+iconKey(s.item.Path)).
		Left(ic.x).Top(ic.y).Size(ic.w, ic.h).
		PressScale(pressScale).
		OnClick(func() { d.launch(idx) }).
		OnDragQuiet(func(ev fairy.DragEvent) bool { return d.onIconDrag(idx, ev) }).
		OnRightClick(d.onRightClick).
		// Иконки перекрывают панель, поэтому drop нужен и на них.
		OnFileDrop(d.onFileDrop).
		AcceptFiles(acceptDroppedFiles).
		DropBorder(fairy.RGBA(120, 180, 255, 0.95))
	if ic.floating && d.overlay.on {
		// Пока оверлей не на экране, иконка видна в основном окне; после его
		// показа элемент остаётся только для получения DragMove/DragEnd.
		box.Opacity(0)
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
	c := d.colors()
	return fairy.Box(
		fairy.Text(letter).FontSize(size*0.42).Bold().Color(c.letterText),
	).WFull().HFull().Center().Radius(size*0.22).
		Fill(c.letterFill).
		Border(1, c.letterBorder)
}
