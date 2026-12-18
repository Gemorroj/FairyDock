package dock

import "math"

// Геометрия дока считается в логических пикселях (1/96 дюйма, как в fairy).
// Логические координаты рабочей области начинаются в её левом верхнем углу,
// ось Y направлена вниз. Панель всегда прижата к левому краю (X = 0).

const (
	labelGap      = 10       // расстояние от панели до подписи
	labelHeight   = 26       // высота плашки подписи
	labelFont     = 13       // размер шрифта подписи
	labelFontName = "Tahoma" // шрифт подписи, как в RocketDock
	labelPadX     = 10       // горизонтальный отступ текста в подписи
	labelMaxW     = 280      // максимальная ширина подписи
	labelRight    = 4        // запас окна справа от подписи
	hideGap       = 6        // на сколько окно прячется левее края экрана
	barRadius     = 16       // радиус скругления панели
	hoverMargin   = 6        // допуск «курсор всё ещё на доке», логические px
	removeMargin  = 28       // на сколько нужно утащить иконку от панели, чтобы удалить
)

// metrics — параметры раскладки в логических пикселях.
type metrics struct {
	base, zoom float32 // размер иконки в покое и под курсором
	zoomWidth  float32 // ширина зоны увеличения в шагах иконок
	pad        float32 // отступ иконок от краёв панели
	n          int     // число элементов
	workW      float32 // размеры рабочей области
	workH      float32
}

// restLayout возвращает верх и низ панели в покое: панель стоит по центру
// рабочей области. Пустой док — квадрат со стороной base + 2*pad.
func restLayout(m metrics) (top, bottom float32) {
	h := float32(max(m.n, 1))*m.base + 2*m.pad
	top = (m.workH - h) / 2
	return top, top + h
}

// zoomTargets заполняет dst целевыми размерами иконок, когда курсор находится
// на высоте cursorY (логические координаты рабочей области). Увеличение
// плавно спадает от иконки под курсором к соседним (косинусное окно) и
// затухает на расстоянии (zoomWidth + 0.5) шагов иконки: при zoomWidth = 2
// заметно увеличиваются иконка под курсором и две соседние с каждой стороны.
func zoomTarget(m metrics, restTop, cursorY float32, index int) float32 {
	radius := (m.zoomWidth + 0.5) * m.base
	center := restTop + m.pad + (float32(index)+0.5)*m.base
	d := float32(math.Abs(float64(cursorY - center)))
	if d >= radius {
		return m.base
	}
	k := 0.5 + 0.5*float32(math.Cos(math.Pi*float64(d/radius)))
	return m.base + (m.zoom-m.base)*k
}

func zoomTargets(m metrics, restTop, cursorY float32, dst []float32) {
	for i := range dst {
		dst[i] = zoomTarget(m, restTop, cursorY, i)
	}
}

// flowResult — результат раскладки иконок по их текущим размерам.
type flowResult struct {
	barTop  float32   // верх панели в координатах рабочей области
	barW    float32   // ширина панели (растёт вместе с иконками)
	barH    float32   // высота панели
	relTops []float32 // верх каждой иконки относительно верха панели
}

// flowLayout раскладывает иконки по текущим размерам sizes так, чтобы точка
// панели под курсором (cursorY) оставалась на месте: иконка растёт и
// раздвигает соседей вверх и вниз, как в RocketDock. Если курсор выше или
// ниже панели, панель растёт/сжимается от ближнего края. Если все размеры
// равны base, результат совпадает с раскладкой в покое.
func flowLayout(m metrics, restTop float32, sizes []float32, cursorY float32) flowResult {
	if len(sizes) == 0 {
		side := m.base + 2*m.pad
		return flowResult{barTop: restTop, barW: side, barH: side}
	}
	sum, maxS := float32(0), m.base
	for _, s := range sizes {
		sum += s
		maxS = max(maxS, s)
	}
	res := flowResult{
		barW:    maxS + 2*m.pad,
		barH:    sum + 2*m.pad,
		relTops: make([]float32, len(sizes)),
	}

	// Непрерывный номер позиции под курсором: u = 0 — верх первой иконки,
	// u = n — низ последней; целая часть — номер иконки, дробная — доля внутри неё.
	u := (cursorY - (restTop + m.pad)) / m.base
	k := int(math.Floor(float64(u)))
	f := u - float32(k)
	if k < 0 {
		k, f = 0, 0
	}
	if k > m.n-1 {
		k, f = m.n-1, 1
	}
	// f может выйти за [0, 1] из-за округления float32 — прижимаем.
	f = min(max(f, 0), 1)

	// Где точка под курсором была в покое и где она окажется в новой раскладке.
	prefix := float32(0)
	for i := 0; i < k; i++ {
		prefix += sizes[i]
	}
	restPoint := restTop + m.pad + (float32(k)+f)*m.base
	newPoint := m.pad + prefix + f*sizes[k]
	res.barTop = restPoint - newPoint

	pos := float32(0)
	for i, s := range sizes {
		res.relTops[i] = m.pad + pos
		pos += s
	}
	return res
}

// labelWidth оценивает ширину плашки подписи. Точно измерить текст до
// отрисовки нельзя, поэтому складываем примерную ширину символов Tahoma 13 px
// (заглавные шире строчных, пробел и точка — узкие) и добавляем небольшой запас,
// чтобы текст не обрезался многоточием.
func labelWidth(title string) float32 {
	var w float32
	for _, r := range title {
		switch {
		case r == ' ':
			w += 3.8
		case r == '.' || r == ',' || r == ':' || r == ';' || r == '!' || r == 'i' || r == 'l' || r == 'I' || r == 'j' || r == '|':
			w += 3.7
		case r >= '0' && r <= '9':
			w += 7.4
		case r >= 'A' && r <= 'Z':
			if r == 'W' || r == 'M' {
				w += 11
			} else if r == 'I' {
				w += 3.5
			} else {
				w += 8.5
			}
		case r >= 'a' && r <= 'z':
			if r == 'w' || r == 'm' {
				w += 10.5
			} else if r == 'i' || r == 'l' || r == 'j' {
				w += 3.2
			} else {
				w += 7
			}
		case r >= 'А' && r <= 'Я' || r == 'Ё':
			w += 8.8
		case r >= 'а' && r <= 'я' || r == 'ё':
			w += 7.6
		default:
			w += 8.6
		}
	}
	w += 2*labelPadX + 2
	return min(max(w, 44), labelMaxW)
}

// activationZone — полоса у левого края экрана (физические пиксели),
// наведение на которую показывает скрытый док.
type activationZone struct {
	left, right, top, bottom int
}

// contains сообщает, попадает ли точка экрана в зону активации.
func (z activationZone) contains(x, y int) bool {
	return x >= z.left && x <= z.right && y >= z.top && y <= z.bottom
}

// dropIndex вычисляет позицию вставки (0..n) для курсора на высоте y:
// верхняя половина слота i — вставка перед i, нижняя — после i.
// iconTop — верх первой иконки в покое (restTop + pad).
func dropIndex(y, iconTop, base float32, n int) int {
	idx := int(math.Round(float64((y - iconTop) / base)))
	return min(max(idx, 0), n)
}

// clampSize ограничивает размер иконки: не меньше базового и не больше
// максимального с небольшим запасом на упругий перелёт пружины.
func clampSize(v, base, zoom float32) float32 {
	return min(max(v, base), zoom*1.25)
}
