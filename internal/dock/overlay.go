package dock

import (
	"log"
	"math"

	"github.com/myparsleycat/fairy"
)

// overlayState — небольшое прозрачное окно поверх дока для перетаскиваемой
// иконки, подписи и её рассыпания при удалении. Пока идёт перетаскивание,
// окно двигается за курсором; между перетаскиваниями оно остаётся видимым
// за пределами рабочей области, чтобы новый кадр готовился заранее.
type overlayState struct {
	win     window
	on      bool    // окно на экране (идёт drag/ghost)
	arming  bool    // новый кадр рисуется за экраном
	armed   bounds  // куда перенести окно после отрисовки
	x, y    float32 // левый верх окна в логических координатах рабочей области
	w, h    float32 // размер окна в логических px
	winRect bounds  // применённый прямоугольник окна в физических px
}

// overlayScene — содержимое оверлея в логических координатах рабочей области.
type overlayScene struct {
	icon  *placedIcon
	label *placedLabel
	ghost *placedGhost
}

// overlaySize подбирает размер окна под увеличенную иконку с подписью и
// запас для разлетающихся при удалении осколков.
func (d *Dock) overlaySize(m metrics) (float32, float32) {
	const shardSpread = 90.0
	iconMax := max(m.zoom, m.base) * 1.25
	w := max(
		iconMax+labelGap+labelMaxW+labelRight+2*m.pad,
		iconMax+2*shardSpread+2*m.pad,
	)
	h := max(iconMax, labelHeight) + 2*shardSpread + 2*m.pad
	if m.workW > 0 {
		w = min(w, m.workW)
	}
	if m.workH > 0 {
		h = min(h, m.workH)
	}
	return w, max(h, 1)
}

func (d *Dock) overlayBoundsAt(ox, oy float32) bounds {
	return bounds{
		x: d.work.Left + int(math.Round(float64(ox)*float64(d.scale))),
		y: d.work.Top + int(math.Round(float64(oy)*float64(d.scale))),
		w: max(1, int(math.Round(float64(d.overlay.w)*float64(d.scale)))),
		h: max(1, int(math.Round(float64(d.overlay.h)*float64(d.scale)))),
	}
}

// moveOverlay перемещает окно без изменения размера.
func (d *Dock) moveOverlay(b bounds) {
	if d.overlay.win == nil || b == d.overlay.winRect {
		return
	}
	d.overlay.winRect = b
	if err := d.pf.SetClientRect(d.overlay.win.HWND(), b.x, b.y, b.w, b.h); err != nil {
		log.Printf("окно перетаскивания: %v", err)
	}
}

func (d *Dock) moveOverlayOffscreen() {
	b := d.overlayBoundsAt(0, 0)
	b.x = d.work.Right + 200
	b.y = d.work.Bottom + 200
	d.moveOverlay(b)
}

// initOverlay один раз показывает окно оверлея за пределами экрана.
func (d *Dock) initOverlay() {
	if d.overlay.win == nil {
		return
	}
	m := d.metrics()
	d.overlay.w, d.overlay.h = d.overlaySize(m)
	d.overlay.x, d.overlay.y = 0, 0
	d.moveOverlayOffscreen()
	d.pf.ShowTopmostNoActivate(d.overlay.win.HWND())
	d.overlay.win.Update()
	d.pf.UpdateWindow(d.overlay.win.HWND())
}

// overlayScene собирает текущее содержимое оверлея.
func (d *Dock) overlayScene(m metrics) overlayScene {
	var s overlayScene
	if d.drag != nil {
		dr := d.drag
		ic := floatingIcon(m, dr)
		s.icon = &ic
		if dr.idx >= 0 && dr.idx < len(d.items.slots) {
			s.label = d.dragLabel(m, dr, ic)
		}
	}
	if d.ghost != nil {
		gh := d.ghost
		p := min(max(1-gh.time/ghostDuration, 0), 1)
		spread := 1 - (1-p)*(1-p)
		opacity := 1 - min(max((p-0.35)/0.65, 0), 1)
		const grid = 4
		size := gh.size
		cell := size / grid
		gx, gy := gh.x-size/2, gh.y-size/2
		shards := make([]placedShard, 0, grid*grid)
		for row := 0; row < grid; row++ {
			for col := 0; col < grid; col++ {
				nx := (float32(col)+0.5)/grid*2 - 1
				ny := (float32(row)+0.5)/grid*2 - 1
				jitter := float32((col*7+row*13)%5 - 2)
				dx := nx*46*spread + jitter*3*spread
				dy := ny*32*spread + 46*p*p
				spin := float32((col*7+row*11)%9-4) * 0.14 * p
				shards = append(shards, placedShard{
					x:        gx + float32(col)*cell + dx,
					y:        gy + float32(row)*cell + dy,
					w:        cell,
					h:        cell,
					imgX:     -float32(col) * cell,
					imgY:     -float32(row) * cell,
					imgW:     size,
					imgH:     size,
					rotation: spin,
					opacity:  opacity,
				})
			}
		}
		s.ghost = &placedGhost{icon: gh.icon, shards: shards}
	}
	return s
}

// extent возвращает общий прямоугольник видимых элементов сцены.
func (s overlayScene) extent() (x0, y0, x1, y1 float32, ok bool) {
	add := func(x, y, w, h float32) {
		if !ok {
			x0, y0, x1, y1, ok = x, y, x+w, y+h, true
			return
		}
		x0, y0 = min(x0, x), min(y0, y)
		x1, y1 = max(x1, x+w), max(y1, y+h)
	}
	if s.icon != nil {
		add(s.icon.x, s.icon.y, s.icon.w, s.icon.h)
	}
	if s.label != nil {
		add(s.label.x, s.label.y, s.label.w, s.label.h)
	}
	return x0, y0, x1, y1, ok
}

// overlayPlacement вычисляет положение окна так, чтобы вся сцена помещалась
// в нём и была прижата к краям рабочей области.
func (d *Dock) overlayPlacement() (bounds, bool) {
	if d.overlay.win == nil {
		return bounds{}, false
	}
	m := d.metrics()
	var x0, y0, x1, y1 float32
	if d.drag == nil && d.ghost != nil {
		// Во время рассыпания окно стоит на месте: осколки летят внутри
		// заранее зарезервированного запаса по краям.
		gh := d.ghost
		x0, y0, x1, y1 = gh.x, gh.y, gh.x, gh.y
	} else {
		var ok bool
		x0, y0, x1, y1, ok = d.overlayScene(m).extent()
		if !ok {
			return bounds{}, false
		}
	}
	ox := (x0+x1)/2 - d.overlay.w/2
	oy := (y0+y1)/2 - d.overlay.h/2
	ox = min(max(ox, 0), max(m.workW-d.overlay.w, 0))
	oy = min(max(oy, 0), max(m.workH-d.overlay.h, 0))
	d.overlay.x, d.overlay.y = ox, oy
	return d.overlayBoundsAt(ox, oy), true
}

func (d *Dock) placeOverlay() {
	if b, ok := d.overlayPlacement(); ok {
		d.moveOverlay(b)
	}
}

// showOverlay начинает подготовку кадра для нового перетаскивания. Кадр
// рисуется, пока окно ещё за экраном; на экран оно переносится из
// OverlayView после отрисовки.
func (d *Dock) showOverlay() {
	if d.overlay.win == nil {
		return
	}
	if d.overlay.on {
		d.overlay.on = false
		d.moveOverlayOffscreen()
	}
	b, ok := d.overlayPlacement()
	if !ok {
		return
	}
	d.overlay.armed = b
	d.overlay.arming = true
	d.overlay.win.Update()
	d.pf.UpdateWindow(d.overlay.win.HWND())
}

func (d *Dock) updateOverlay() {
	if d.overlay.win != nil && d.overlay.on {
		d.placeOverlay()
		d.overlay.win.Update()
	}
}

// hideOverlay убирает окно за экран и очищает кадр.
func (d *Dock) hideOverlay() {
	if d.overlay.win == nil {
		return
	}
	d.overlay.arming = false
	if !d.overlay.on {
		return
	}
	d.overlay.on = false
	d.moveOverlayOffscreen()
	d.overlay.win.Update()
}

// syncOverlay прячет оверлей после завершения drag/ghost и перерисовывает
// его только когда изменилось его собственное содержимое.
func (d *Dock) syncOverlay(overlayDirty bool) {
	if d.overlay.win == nil {
		return
	}
	if d.drag == nil && d.ghost == nil {
		if d.overlay.on {
			d.hideOverlay()
		}
		return
	}
	if overlayDirty {
		d.updateOverlay()
	}
}

// OverlayView строит содержимое окна-оверлея. Координаты элементов
// переводятся из рабочей области в логические координаты этого окна.
func (d *Dock) OverlayView(cx *fairy.Cx) *fairy.El {
	m := d.metrics()
	sc := float32(1)
	if d.overlay.win != nil {
		if s := d.overlay.win.Scale(); s > 0 {
			sc = d.scale / s
		}
	}
	scene := d.overlayScene(m)
	if d.overlay.arming && scene.icon != nil && !d.overlay.on {
		d.overlay.arming = false
		armed := d.overlay.armed
		d.overlay.win.PostQuiet(func() {
			if d.overlay.win == nil || d.overlay.on || d.drag == nil {
				return
			}
			// Кадр с иконкой уже отрисован за экраном. Переносим окно на
			// место и дожидаемся композиции, и только потом скрываем иконку
			// в основном окне — так она не пропадает ни на кадр.
			d.moveOverlay(armed)
			d.pf.FlushDwm()
			d.overlay.on = true
			d.w.Update()
		})
	}
	root := fairy.Box().Key("overlay").WFull().HFull().PassThrough()

	var iconEl *fairy.El
	if ic := scene.icon; ic != nil && ic.slot >= 0 && ic.slot < len(d.items.slots) {
		opacity := float32(1)
		if d.drag != nil && d.drag.overRemove {
			opacity = 0.45
		}
		iconEl = fairy.Box(d.iconContent(d.items.slots[ic.slot], ic.w*sc)).
			Key("overlay-icon").
			Left((ic.x-d.overlay.x)*sc).Top((ic.y-d.overlay.y)*sc).Size(ic.w*sc, ic.h*sc).
			Scale(pressScale).
			Opacity(opacity)
	} else {
		iconEl = fairy.Box().Key("overlay-icon").Hidden(true)
	}
	root.Child(iconEl)

	var shardEls []*fairy.El
	if gh := scene.ghost; gh != nil && gh.icon != nil {
		for _, sh := range gh.shards {
			img := fairy.ImageEl(gh.icon).
				Left(sh.imgX*sc).Top(sh.imgY*sc).Size(sh.imgW*sc, sh.imgH*sc).
				Fit(fairy.FitContain)
			shardEls = append(shardEls, fairy.Box(img).
				Clip().
				Left((sh.x-d.overlay.x)*sc).Top((sh.y-d.overlay.y)*sc).Size(sh.w*sc, sh.h*sc).
				Scale(pressScale).
				Rotate(sh.rotation).
				Opacity(sh.opacity))
		}
	}
	root.Child(fairy.Box(shardEls...).
		Key("overlay-ghost").
		Hidden(scene.ghost == nil))

	lb := scene.label
	if lb == nil {
		lb = &placedLabel{}
	}
	c := d.colors()
	root.Child(fairy.Box(
		fairy.Text(lb.text).
			Font(labelFontName).FontSize(labelFont*sc).NoWrap().Ellipsis().
			Color(c.labelText),
	).
		Key("overlay-label").
		Left((lb.x-d.overlay.x)*sc).Top((lb.y-d.overlay.y)*sc).Size(lb.w*sc, lb.h*sc).
		Hidden(scene.label == nil).
		PadXY(labelPadX*sc, 0).Center().
		Radius(7*sc).
		Border(1, c.labelBorder).
		Fill(c.labelFill))
	return root
}
