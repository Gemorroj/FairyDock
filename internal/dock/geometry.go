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
	ghostDuration   = 0.45 // длительность рассыпания иконки при удалении, секунды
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
	zoomWidth  float32 // радиус зоны увеличения в шагах слотов
	pad        float32 // отступ иконок от краёв панели
	spacing    float32 // промежуток между иконками в покое
	n          int     // число элементов
	workW      float32 // размеры рабочей области
	workH      float32
}

// pitch возвращает шаг между центрами соседних слотов.
func (m metrics) pitch() float32 { return m.base + m.spacing }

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
// iconTop — верх первой иконки в покое (restContentTop), spacing — промежуток
// между иконками.
func dropIndex(y, iconTop, base, spacing float32, n int) int {
	pitch := base + spacing
	idx := int(math.Floor(float64((y-iconTop-base/2)/pitch))) + 1
	return min(max(idx, 0), n)
}

// clampSize ограничивает размер иконки базовым и максимальным размером.
// Упругий перелёт пружины сверх zoom срезается: он меньше процента delta и
// визуально незаметен, зато не требует лишнего резерва высоты подложки.
func clampSize(v, base, zoom float32) float32 {
	return min(max(v, base), max(base, zoom))
}

// approach экспоненциально приближает cur к target за шаг с коэффициентом k.
// Сообщает, изменилось ли значение (с точностью до 0.05).
func approach(cur, target, k float32) (float32, bool) {
	diff := target - cur
	if math.Abs(float64(diff)) <= 0.05 {
		return target, cur != target
	}
	return cur + diff*k, true
}

// smoothPositions приближает координаты dst к target, пропуская индекс skip
// (skip < 0 — без пропуска). Сообщает, были ли изменения.
func smoothPositions(dst, target []float32, skip int, k float32) bool {
	changed := false
	for j := range dst {
		if j == skip || j >= len(target) {
			continue
		}
		if v, ch := approach(dst[j], target[j], k); ch {
			dst[j] = v
			changed = true
		}
	}
	return changed
}
