package dock

import "math"

// zoomShift — вынос увеличенной иконки вправо на 1 px прироста размера.
const zoomShift = 0.4

// zoomRadius возвращает радиус зоны увеличения в пикселях. Минимальный
// радиус чуть больше половины шага слота, чтобы на середине между иконками
// косинусное окно не вырождалось в ноль (иначе нормировка 0/0).
func zoomRadius(m metrics) float32 {
	pitch := m.pitch()
	radius := m.zoomWidth * pitch
	if radius <= pitch/2 {
		radius = pitch * 0.51
	}
	return radius
}

// rawZoomWeight — косинусное окно увеличения в квадрате: резко спадает от
// центра и плавно затухает до нуля на радиусе.
func rawZoomWeight(d, radius float32) float32 {
	if radius <= 0 || d >= radius {
		return 0
	}
	k := 0.5 + 0.5*float32(math.Cos(math.Pi*float64(d/radius)))
	return k * k
}

// zoomWeightSum возвращает сумму весов бесконечной решётки слотов, когда
// курсор стоит точно на центре иконки. Это бюджет увеличения: при движении
// курсора по центральным иконкам сумма весов остаётся той же, поэтому
// внешние иконки и подложка не двигаются.
func zoomWeightSum(m metrics) float32 {
	pitch := m.pitch()
	radius := zoomRadius(m)
	sum := float32(1)
	for k := 1; float32(k)*pitch < radius; k++ {
		sum += 2 * rawZoomWeight(float32(k)*pitch, radius)
	}
	return sum
}

// infiniteZoomWeightSum суммирует веса решётки слотов для фазы курсора
// относительно ближайшего центра слота.
func infiniteZoomWeightSum(pitch, radius, phase float32) float32 {
	lim := int(math.Ceil(float64(radius/pitch))) + 1
	var sum float32
	for k := -lim; k <= lim; k++ {
		d := float32(math.Abs(float64(float32(k)-phase))) * pitch
		sum += rawZoomWeight(d, radius)
	}
	return sum
}

// zoomMaxGrowth — максимальный суммарный прирост высоты стека при
// увеличении: delta × бюджет весов локальной группы.
func zoomMaxGrowth(m metrics) float32 {
	if m.n == 0 || m.zoom <= m.base {
		return 0
	}
	return (m.zoom - m.base) * zoomWeightSum(m)
}

// zoomReserve — постоянный запас подложки под увеличение: половина
// максимального прироста. Остальная половина остаётся прозрачным запасом
// окна, так что иконки лишь чуть выступают за подложку.
func zoomReserve(m metrics) float32 {
	return zoomMaxGrowth(m) / 2
}

// zoomOverflowMargin — прозрачный запас окна под выступ увеличенного стека
// за подложку (с сохранением pad вокруг крайних иконок).
func zoomOverflowMargin(m metrics) float32 {
	return (zoomMaxGrowth(m) - zoomReserve(m)) / 2
}

// iconShiftX возвращает горизонтальный вынос иконки вправо при увеличении.
func iconShiftX(m metrics, size float32) float32 {
	return max(0, size-m.base) * zoomShift
}

// rebalanceZoomWeights распределяет targetTotal между весами пропорционально
// им, не позволяя отдельному весу превысить 1.
func rebalanceZoomWeights(weights []float32, targetTotal float32) {
	var total float32
	for _, w := range weights {
		total += w
	}
	deficit := targetTotal - total
	for iter := 0; iter < len(weights) && deficit > 1e-4; iter++ {
		var available float32
		for _, w := range weights {
			if w > 0 && w < 1-1e-5 {
				available += w
			}
		}
		if available <= 1e-6 {
			return
		}
		factor := 1 + deficit/available
		var used float32
		for i, w := range weights {
			if w <= 0 || w >= 1-1e-5 {
				continue
			}
			nw := min(1, w*factor)
			used += nw - w
			weights[i] = nw
		}
		if used <= 1e-6 {
			return
		}
		deficit -= used
	}
}

// zoomTargets заполняет dst целевыми размерами иконок для курсора на высоте
// cursorY. Веса косинусного окна нормируются по бесконечной решётке так,
// чтобы сумма весов была постоянной; у краёв недостающий бюджет плавно
// возвращается реальным иконкам, поэтому суммарная высота стека не меняется
// и внешние иконки не подъезжают.
func zoomTargets(m metrics, restTop, cursorY float32, dst []float32) {
	delta := m.zoom - m.base
	if delta <= 0 {
		for i := range dst {
			dst[i] = m.base
		}
		return
	}
	pitch := m.pitch()
	radius := zoomRadius(m)
	budget := zoomWeightSum(m)
	t := (cursorY - slotCenterY(m, restTop, 0)) / pitch
	nearest := math.Round(float64(t))
	phase := t - float32(nearest)
	infinite := infiniteZoomWeightSum(pitch, radius, phase)
	scale := budget / infinite

	var rawTotal float32
	for i := range dst {
		d := float32(math.Abs(float64(cursorY - slotCenterY(m, restTop, i))))
		raw := rawZoomWeight(d, radius)
		rawTotal += raw
		dst[i] = min(max(raw*scale, 0), 1)
	}
	coverage := min(max(rawTotal/infinite, 0), 1)
	missing := 1 - coverage
	rebalanceZoomWeights(dst, budget*(1-missing*missing*missing))
	for i := range dst {
		dst[i] = m.base + delta*dst[i]
	}
}
