package dock

import "math"

// Геометрия дока считается в логических пикселях (1/96 дюйма, как в fairy).
// Логические координаты рабочей области начинаются в её левом верхнем углу,
// ось Y направлена вниз. Панель всегда прижата к левому краю (X = 0).

const (
	labelGap      = 10       // расстояние от панели до подписи
	labelHeight   = 26       // высота плашки подписи
	labelFont     = 13       // размер шрифта подписи
	labelFontName = "Tahoma" // шрифт подписи
	labelPadX     = 10       // горизонтальный отступ текста в подписи
	labelMaxW     = 280      // максимальная ширина подписи
	labelRight    = 4        // запас окна справа от подписи
	hideGap       = 6        // на сколько окно прячется левее края экрана
	barRadius     = 16       // радиус скругления панели
	hoverMargin   = 6        // допуск «курсор всё ещё на доке», логические px
	removeMargin  = 28       // на сколько нужно утащить иконку от панели, чтобы удалить

	bounceDuration  = 1.0  // длительность прыжка иконки после клика, секунды
	bounceAmplitude = 22.0 // на сколько логических px иконка отпрыгивает от панели
)

// bounceOffset возвращает горизонтальное смещение иконки при прыжке после
// клика: два плавных затухающих отскока вправо от панели.
func bounceOffset(remaining float32) float32 {
	if remaining <= 0 {
		return 0
	}
	t := 1 - remaining/bounceDuration
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	s := float32(math.Sin(math.Pi * 2 * float64(t)))
	return bounceAmplitude * (1 - 0.45*t) * s * s
}

// metrics — параметры раскладки в логических пикселях.
type metrics struct {
	base, zoom float32 // размер иконки в покое и под курсором
	zoomWidth  float32 // радиус зоны увеличения в шагах иконок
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

// verticalOverflowMargin — постоянный запас окна сверху и снизу подложки под
// её рост при увеличении иконок. Сама подложка меняет высоту вместе с
// иконками, но окно по вертикали остаётся неподвижным.
func verticalOverflowMargin(m metrics) float32 {
	if m.n == 0 {
		return 0
	}
	return m.zoom - m.base + 2*m.pad
}

// zoomTarget возвращает целевой размер иконки index, когда курсор находится
// на высоте cursorY (логические координаты рабочей области). Увеличение
// плавно спадает от иконки под курсором к соседним (косинусное окно) и
// затухает на расстоянии zoomWidth шагов иконки. При zoomWidth = 2 радиус
// равен двум шагам: под курсором увеличиваются три иконки (текущая и соседи),
// а между иконками — максимум четыре.
func zoomTarget(m metrics, restTop, cursorY float32, index int) float32 {
	radius := m.zoomWidth * m.base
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
	barTop  float32   // верх подложки в координатах рабочей области
	barW    float32   // ширина, нужная под самую большую иконку с отступами
	barH    float32   // высота подложки (сумма размеров иконок и отступы)
	relTops []float32 // верх каждой иконки относительно верха подложки
}

// flowLayout раскладывает иконки по текущим размерам sizes внутри панели.
// Стек иконок центрируется относительно центра панели в покое: при росте
// иконок подложка симметрично увеличивается, а не «прыгает» вслед за
// курсором. Если все размеры равны base, результат совпадает с раскладкой в
// покое.
func flowLayout(m metrics, restTop float32, sizes []float32) flowResult {
	restH := float32(max(m.n, 1))*m.base + 2*m.pad
	center := restTop + restH/2
	if len(sizes) == 0 {
		side := m.base + 2*m.pad
		return flowResult{barTop: center - side/2, barW: side, barH: side}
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
	res.barTop = center - res.barH/2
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
