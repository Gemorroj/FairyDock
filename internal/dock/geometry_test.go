package dock

import (
	"io"
	"log/slog"
	"math"
	"testing"

	"github.com/Gemorroj/FairyDock/internal/config"
	"github.com/Gemorroj/FairyDock/internal/win32"
)

func approx(t *testing.T, name string, got, want float32) {
	t.Helper()
	if math.Abs(float64(got-want)) > 0.01 {
		t.Errorf("%s = %.3f, хотели %.3f", name, got, want)
	}
}

func testMetrics(n int) metrics {
	return metrics{base: 48, zoom: 112, zoomWidth: 1.5, pad: 8, n: n, workW: 2560, workH: 1392}
}

func TestRestLayout(t *testing.T) {
	m := testMetrics(13)
	top, bottom := restLayout(m)
	h := panelHeight(m)
	approx(t, "top", top, (1392-h)/2)
	approx(t, "bottom", bottom, top+h)
	approx(t, "центр", (top+bottom)/2, 696)
	if zoomOverflowMargin(m) <= 0 {
		t.Fatalf("нет запаса окна под увеличение: %v", zoomOverflowMargin(m))
	}

	// Пустой док — квадрат со стороной base + 2*pad.
	empty := testMetrics(0)
	top, bottom = restLayout(empty)
	approx(t, "пустой: высота", bottom-top, 64)
	approx(t, "пустой: центр", (top+bottom)/2, 696)
}

func TestZoomTargets(t *testing.T) {
	m := testMetrics(13)
	restTop, _ := restLayout(m)
	cursorY := slotCenterY(m, restTop, 6) // центр седьмой иконки

	dst := make([]float32, 13)
	zoomTargets(m, restTop, cursorY, dst)

	approx(t, "под курсором", dst[6], 112)
	// Увеличиваются только три иконки: текущая и соседи вплотную.
	approx(t, "сосед сверху", dst[5], dst[7])
	if dst[6] <= dst[5] || dst[5] <= m.base {
		t.Errorf("увеличение должно спадать от иконки под курсором: %v", dst[4:9])
	}
	// Спад резкий: сосед получает лишь малую долю прироста размера.
	if dst[5] >= m.base+(m.zoom-m.base)*0.1 {
		t.Errorf("увеличение соседа слишком сильное: %v при базовом %v", dst[5], m.base)
	}
	if dst[4] != 48 || dst[8] != 48 {
		t.Errorf("иконки через одну не должны увеличиваться: %v", dst[3:10])
	}
	// Далёкие иконки остаются базового размера.
	if dst[3] != 48 || dst[2] != 48 || dst[0] != 48 {
		t.Errorf("далёкие иконки не должны увеличиваться: %v", dst[:7])
	}
	for i, s := range dst {
		if s < m.base-0.001 || s > m.zoom+0.001 {
			t.Errorf("размер иконки %d вне диапазона: %v", i, s)
		}
	}

	// Курсор далеко от панели — все иконки базового размера.
	zoomTargets(m, restTop, -500, dst)
	for i, s := range dst {
		if s != m.base {
			t.Errorf("иконка %d: размер %v, хотели базовый", i, s)
		}
	}
}

func TestZoomTargetsBoundary(t *testing.T) {
	m := testMetrics(5)
	restTop, _ := restLayout(m)
	dst := make([]float32, 5)
	// Курсор на нижней границе радиуса от центра иконки: увеличения уже нет.
	center := slotCenterY(m, restTop, 2)
	radius := m.zoomWidth * m.pitch()
	zoomTargets(m, restTop, center+radius, dst)
	approx(t, "на границе радиуса", dst[2], 48)
}

func TestZoomAffectedCount(t *testing.T) {
	m := testMetrics(9)
	restTop, _ := restLayout(m)
	dst := make([]float32, 9)
	center := func(i int) float32 {
		return slotCenterY(m, restTop, i)
	}
	affected := func(cursorY float32) int {
		zoomTargets(m, restTop, cursorY, dst)
		n := 0
		for _, s := range dst {
			if s > m.base+0.01 {
				n++
			}
		}
		return n
	}

	// Курсор ровно на центре иконки — увеличиваются три иконки.
	if got := affected(center(4)); got != 3 {
		t.Errorf("под курсором увеличено %d иконок, хотели 3", got)
	}
	// Курсор между иконками — только две ближайшие.
	if got := affected(center(4) + m.base/2); got != 2 {
		t.Errorf("между иконками увеличено %d иконок, хотели 2", got)
	}
	// В любой точке не больше трёх.
	for i := -10; i <= 10; i++ {
		y := center(4) + float32(i)*m.base/20
		if got := affected(y); got > 3 {
			t.Fatalf("в точке offset=%d/20 увеличено %d иконок (>3)", i, got)
		}
	}
}

func TestZoomAffectedCountAtMaxWidth(t *testing.T) {
	m := testMetrics(10)
	m.zoomWidth = 3
	restTop, _ := restLayout(m)
	dst := make([]float32, 10)
	center := func(i int) float32 { return slotCenterY(m, restTop, i) }
	affected := func(cursorY float32) int {
		zoomTargets(m, restTop, cursorY, dst)
		n := 0
		for _, s := range dst {
			if s > m.base+0.01 {
				n++
			}
		}
		return n
	}
	if got := affected(center(5)); got != 5 {
		t.Errorf("на центре иконки увеличено %d, хотели 5", got)
	}
	// Между иконками увеличиваются до шести: по три с каждой стороны.
	if got := affected(center(5) + m.pitch()/2); got != 6 {
		t.Errorf("между иконками увеличено %d, хотели 6", got)
	}
	for i := -20; i <= 20; i++ {
		if got := affected(center(5) + float32(i)*m.pitch()/20); got > 6 {
			t.Fatalf("в точке offset=%d/20 увеличено %d (>6)", i, got)
		}
	}
	// На границе радиуса увеличения нет; около неё значение остаётся
	// в допустимом диапазоне (косинусное окно затухает плавно).
	radius := m.zoomWidth * m.pitch()
	zoomTargets(m, restTop, center(5)+radius, dst)
	if dst[5] != m.base {
		t.Errorf("на границе радиуса размер %v, хотели базовый", dst[5])
	}
	zoomTargets(m, restTop, center(5)+radius-0.01, dst)
	if dst[5] < m.base || dst[5] > m.zoom {
		t.Errorf("около границы радиуса размер вне диапазона: %v", dst[5])
	}
}

func TestArrangeIconsAtRest(t *testing.T) {
	m := testMetrics(4)
	restTop, _ := restLayout(m)
	sizes := []float32{48, 48, 48, 48}
	pl := arrangeIcons(m, restTop, sizes, 0, 0, -1)

	approx(t, "barTop", pl.barTop, restTop)
	approx(t, "barH", pl.barH, panelHeight(m))
	top := restContentTop(m, restTop)
	for i, y := range pl.tops {
		approx(t, "top", y, top+float32(i)*m.pitch())
	}
}

func TestArrangeCentralIconsDoNotGrowPanel(t *testing.T) {
	m := testMetrics(5)
	restTop, restBottom := restLayout(m)
	restCenter := (restTop + restBottom) / 2
	sizes := []float32{48, 50, 112, 50, 48}
	pl := arrangeIcons(m, restTop, sizes, 0, 0, -1)

	// Высота подложки постоянная, стек центрирован и идёт без наложений.
	approx(t, "barH", pl.barH, panelHeight(m))
	approx(t, "barTop", pl.barTop, restTop)
	approx(t, "центр панели", pl.barTop+pl.barH/2, restCenter)
	stackH := float32(0)
	for _, s := range sizes {
		stackH += s
	}
	stackH += float32(len(sizes)-1) * m.spacing
	approx(t, "верх стека", pl.tops[0], restCenter-stackH/2)
	for i := 1; i < len(sizes); i++ {
		want := pl.tops[i-1] + sizes[i-1] + m.spacing
		approx(t, "стык иконок", pl.tops[i], want)
	}
	// При увеличении стек может выступать за подложку, но окно с запасом
	// layoutMargin вмещает его целиком с отступом pad.
	margin := layoutMargin(m, restTop, restBottom, pl.barTop, pl.barH)
	if pl.tops[0] < restTop-margin+m.pad-0.01 ||
		pl.tops[len(sizes)-1]+sizes[len(sizes)-1] > restBottom+margin-m.pad+0.01 {
		t.Errorf("стек вышел за допустимый выступ окна")
	}
}

func TestArrangeReserveFitsMaxZoom(t *testing.T) {
	cases := []struct {
		base, zoom, zoomWidth, pad float32
		n                          int
	}{
		{64, 120, 1.5, 8, 6},
		{48, 112, 1.5, 8, 13},
		{64, 120, 3, 8, 8},
		{16, 17, 0.5, 0, 1},
		{64, 16, 3, 8, 4},
	}
	for _, c := range cases {
		m := metrics{base: c.base, zoom: c.zoom, zoomWidth: c.zoomWidth, pad: c.pad, n: c.n, workW: 1000, workH: 2000}
		restTop, restBottom := restLayout(m)
		baseBarH := panelHeight(m)
		if c.zoom <= c.base {
			approx(t, "без увеличения запаса нет", zoomOverflowMargin(m), 0)
		}
		for _, cursor := range []float32{slotCenterY(m, restTop, 0), restContentTop(m, restTop), slotCenterY(m, restTop, c.n/2), restBottom} {
			dst := make([]float32, c.n)
			zoomTargets(m, restTop, cursor, dst)
			var extra float32
			for _, s := range dst {
				if m.zoom > m.base {
					if s < m.base-0.001 || s > m.zoom+0.001 {
						t.Errorf("размер %v вне диапазона [%v,%v]", s, m.base, m.zoom)
					}
				} else if s != m.base {
					t.Errorf("без увеличения размер %v, хотели базовый %v", s, m.base)
				}
				extra += max(0, s-m.base)
			}
			if extra > zoomMaxGrowth(m)+0.01 {
				t.Errorf("base=%v zoom=%v R=%v: прирост %v больше максимального %v", c.base, c.zoom, c.zoomWidth, extra, zoomMaxGrowth(m))
			}
			// Стек не накладывается, подложка постоянна, а окно вмещает выступ.
			pl := arrangeIcons(m, restTop, dst, 0, 0, -1)
			approx(t, "barH фиксирована", pl.barH, baseBarH)
			approx(t, "barTop фиксирован", pl.barTop, restTop)
			margin := layoutMargin(m, restTop, restBottom, pl.barTop, pl.barH)
			for i := 1; i < len(dst); i++ {
				want := pl.tops[i-1] + dst[i-1] + m.spacing
				approx(t, "стык иконок", pl.tops[i], want)
			}
			if len(pl.tops) > 0 {
				topPad := pl.tops[0] - (restTop - margin)
				bottomPad := (restBottom + margin) - (pl.tops[len(pl.tops)-1] + dst[len(dst)-1])
				if topPad < m.pad-0.01 || bottomPad < m.pad-0.01 {
					t.Errorf("окно не вмещает стек: отступы %v/%v < pad %v", topPad, bottomPad, m.pad)
				}
			}
		}
	}
}

func TestZoomBudgetIsConstantInCenter(t *testing.T) {
	m := testMetrics(13)
	m.zoomWidth = 1.5
	restTop, _ := restLayout(m)
	budget := (m.zoom - m.base) * zoomWeightSum(m)
	dst := make([]float32, 13)
	base := slotCenterY(m, restTop, 6)
	for i := -20; i <= 20; i++ {
		y := base + float32(i)*m.pitch()/20
		zoomTargets(m, restTop, y, dst)
		var extra float32
		for _, s := range dst {
			extra += s - m.base
		}
		approx(t, "бюджет увеличения", extra, budget)
	}
}

func TestZoomBudgetAtEdges(t *testing.T) {
	for _, zoomWidth := range []float32{1.5, 3} {
		m := testMetrics(9)
		m.zoomWidth = zoomWidth
		restTop, _ := restLayout(m)
		budget := (m.zoom - m.base) * zoomWeightSum(m)
		dst := make([]float32, 9)
		for _, cursor := range []float32{slotCenterY(m, restTop, 0), slotCenterY(m, restTop, 1), slotCenterY(m, restTop, 4)} {
			zoomTargets(m, restTop, cursor, dst)
			var extra float32
			for _, s := range dst {
				extra += s - m.base
			}
			// У края бюджет компенсируется не полностью (где-то нет соседей),
			// но отклонение мало и плавно затухает к границе.
			if diff := math.Abs(float64(extra - budget)); diff > 5 {
				t.Errorf("zoomWidth=%v: прирост у края %v далёк от бюджета %v", zoomWidth, extra, budget)
			}
			if zoomWidth == 1.5 {
				if diff := math.Abs(float64(extra - budget)); diff > 0.5 {
					t.Errorf("zoomWidth=1.5: прирост у края %v, хотели ~%v", extra, budget)
				}
			}
		}
	}
}

func TestArrangeSingleIcon(t *testing.T) {
	m := testMetrics(1)
	restTop, _ := restLayout(m)
	pl := arrangeIcons(m, restTop, []float32{112}, 0, 0, -1)
	approx(t, "barH", pl.barH, panelHeight(m))
	approx(t, "barTop", pl.barTop, restTop)
	approx(t, "центр иконки", pl.tops[0]+56, restTop+panelHeight(m)/2)
}

func TestArrangeEmpty(t *testing.T) {
	m := testMetrics(0)
	restTop, _ := restLayout(m)
	pl := arrangeIcons(m, restTop, nil, 0, 0, -1)
	approx(t, "barTop", pl.barTop, restTop)
	approx(t, "barH", pl.barH, m.base+2*m.pad)
	if len(pl.tops) != 0 {
		t.Errorf("tops = %v, хотели пусто", pl.tops)
	}
}

func TestArrangeFilePreviewGap(t *testing.T) {
	m := testMetrics(3)
	restTop, _ := restLayout(m)
	center := restTop + panelHeight(m)/2
	sizes := []float32{48, 48, 48}
	pl := arrangeIcons(m, restTop, sizes, m.base, 1, -1)

	// Промежуток вставляется перед второй иконкой и временно растит подложку.
	approx(t, "barTop", pl.barTop, restTop-m.base/2)
	approx(t, "barH", pl.barH, panelHeight(m)+m.base)
	stackH := float32(3*m.base + m.base)
	stackTop := center - stackH/2
	approx(t, "иконка 0", pl.tops[0], stackTop)
	approx(t, "иконка 1", pl.tops[1], stackTop+2*m.base)
	approx(t, "иконка 2", pl.tops[2], stackTop+3*m.base)
}

func TestArrangeDragCollapseMovesIconsToCenter(t *testing.T) {
	m := testMetrics(3)
	restTop, _ := restLayout(m)
	centerY := restTop + panelHeight(m)/2
	sizes := []float32{48, 48, 48}
	center := func(pl placement, i int) float32 { return pl.tops[i] + 24 }

	start := arrangeIcons(m, restTop, sizes, m.base, 1, 1)
	approx(t, "старт: иконка 0", center(start, 0), slotCenterY(m, restTop, 0))
	approx(t, "старт: иконка 2", center(start, 2), slotCenterY(m, restTop, 2))

	dropped := arrangeIcons(m, restTop, sizes, 0, 1, 1)
	approx(t, "схлопнуто: иконка 0", center(dropped, 0), centerY-m.base/2)
	approx(t, "схлопнуто: иконка 2", center(dropped, 2), centerY+m.base/2)
	approx(t, "высота не меняется", dropped.barH, start.barH)
}

func TestArrangeWithSpacing(t *testing.T) {
	m := testMetrics(3)
	m.spacing = 8
	restTop, restBottom := restLayout(m)
	wantH := panelHeight(m)
	approx(t, "panelHeight", restBottom-restTop, wantH)
	pl := arrangeIcons(m, restTop, []float32{48, 48, 48}, 0, 0, -1)
	approx(t, "barTop", pl.barTop, restTop)
	approx(t, "barH", pl.barH, wantH)
	top := restContentTop(m, restTop)
	for i := range 3 {
		approx(t, "верх иконки", pl.tops[i], top+float32(i)*(m.base+m.spacing))
	}
}

func TestDropIndex(t *testing.T) {
	const iconTop, base, n = float32(100), float32(48), 3
	cases := []struct {
		y    float32
		want int
	}{
		{-1000, 0},
		{100, 0},       // верх первой иконки
		{100 + 10, 0},  // верхняя половина первой — вставка перед ней
		{100 + 40, 1},  // нижняя половина первой — вставка после неё
		{100 + 58, 1},  // верхняя половина второй
		{100 + 88, 2},  // нижняя половина второй
		{100 + 106, 2}, // верхняя половина третьей
		{100 + 136, 3}, // нижняя половина третьей — вставка в конец
		{100 + 144, 3}, // низ последней иконки
		{1000, 3},
	}
	for _, c := range cases {
		if got := dropIndex(c.y, iconTop, base, 0, n); got != c.want {
			t.Errorf("dropIndex(%v) = %d, хотели %d", c.y, got, c.want)
		}
	}
	if got := dropIndex(500, iconTop, base, 0, 0); got != 0 {
		t.Errorf("dropIndex для пустого дока = %d, хотели 0", got)
	}
	// С промежутком между иконками границы вставки остаются на центрах слотов.
	const spacing = float32(8)
	pitch := base + spacing
	for _, c := range []struct {
		y    float32
		want int
	}{
		{iconTop + base/2 - 1, 0},
		{iconTop + base/2 + 1, 1},
		{iconTop + pitch + base/2 - 1, 1},
		{iconTop + pitch + base/2 + 1, 2},
		{iconTop + 2*pitch + base/2 + 1, 3},
	} {
		if got := dropIndex(c.y, iconTop, base, spacing, n); got != c.want {
			t.Errorf("dropIndex с промежутком (%v) = %d, хотели %d", c.y, got, c.want)
		}
	}
}

func TestActivationZone(t *testing.T) {
	z := activationZone{left: 0, right: 2, top: 100, bottom: 200}
	if !z.contains(0, 150) || !z.contains(2, 100) || !z.contains(1, 200) {
		t.Error("точка внутри зоны не распознана")
	}
	if z.contains(3, 150) || z.contains(0, 99) || z.contains(0, 201) || z.contains(-1, 150) {
		t.Error("точка вне зоны распознана как внутри")
	}
}

func TestLabelWidth(t *testing.T) {
	if w := labelWidth(""); w < 44 {
		t.Errorf("пустая подпись слишком узкая: %v", w)
	}
	long := "Очень длинное название приложения, которое не поместится"
	if w := labelWidth(long); w != labelMaxW {
		t.Errorf("длинная подпись не ограничена: %v", w)
	}
	if labelWidth("dmaster") >= labelWidth("Очень длинное название") {
		t.Error("ширина должна расти с длиной текста")
	}
	// Проверка на реальных подписях: оценка не должна быть меньше измеренной
	// ширины текста Tahoma 13 px (иначе подпись обрежется многоточием).
	measured := map[string]float32{
		"TOTALCMD64":        79.5,
		"WinSCP":            44.2,
		"PAGEANT":           55,
		"Firefox":           38.9,
		"Yandex":            42,
		"AkelPad":           45.3,
		"PhpStorm 2026.3.2": 110.4,
		"GoLand 2026.3.2":   98,
		"KeePass":           46.9,
		"dmaster":           46.6,
		"xnviewmp":          57.7,
		"Telegram":          53.9,
	}
	for title, textW := range measured {
		w := labelWidth(title)
		if w < 2*labelPadX+textW {
			t.Errorf("labelWidth(%q) = %.1f, а текст занимает %.1f + отступы %.1f", title, w, textW, float32(2*labelPadX))
		}
	}
}

func TestIdleAfterSettle(t *testing.T) {
	cfg := config.Default()
	cfg.Items = []config.Item{{Path: `C:\a.exe`}, {Path: `C:\b.exe`}, {Path: `C:\c.exe`}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(nil, cfg, "", logger)
	d.scale = 1
	d.work = win32.Rect{Right: 1000, Bottom: 1392}
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	// Окно показано в покое: 3 иконки + промежутки + отступы и резерв.
	m := d.metrics()
	restTop, _ := restLayout(m)
	d.winX, d.winY = 0, int(restTop)
	d.cursorX, d.cursorY = 20, slotCenterY(m, restTop, 1) // центр второй иконки

	// Крутим кадры, пока пружины размеров не успокоятся; применённые границы
	// окна обновляем, как это делает syncBoundsFromTick.
	applyBounds := func() {
		b := d.desiredBounds()
		d.winX, d.winY, d.winW, d.winH = b.x, b.y, b.w, b.h
	}
	applyBounds()
	for range 600 {
		d.stepHover()
		d.stepSizes(1.0 / 144)
		applyBounds()
	}
	if d.hoverIdx != 1 {
		t.Fatalf("hoverIdx = %d, хотели 1", d.hoverIdx)
	}
	if !d.idle() {
		t.Error("после успокоения при курсоре на панели док должен быть idle")
	}

	// Курсор сдвинулся на третью иконку: после нескольких кадров анимации
	// наведение должно смениться на неё.
	d.cursorY = slotCenterY(m, restTop, 2)
	for range 60 {
		d.stepHover()
		if d.hoverIdx == 2 {
			break
		}
		d.stepSizes(1.0 / 144)
	}
	if d.hoverIdx != 2 {
		t.Fatalf("наведение должно смениться на третью иконку, hoverIdx = %d", d.hoverIdx)
	}
	d.stepSizes(1.0 / 144)
	if d.idle() {
		t.Error("после сдвига курсора док не должен быть idle")
	}

	// Курсор ушёл с панели: идёт отсчёт автоскрытия — тоже не idle.
	d.cursorX = 20
	d.cursorY = restTop - 100
	d.stepHover()
	for range 600 {
		d.stepSizes(1.0 / 144)
	}
	if d.idle() {
		t.Error("при курсоре вне панели док не должен быть idle")
	}
}

func TestBounceOffset(t *testing.T) {
	if got := bounceOffset(0); got != 0 {
		t.Errorf("bounceOffset(0) = %v, хотели 0", got)
	}
	if got := bounceOffset(bounceDuration); got != 0 {
		t.Errorf("bounceOffset(конец) = %v, хотели 0", got)
	}
	maxSeen := float32(0)
	for i := 0; i <= 100; i++ {
		remaining := bounceDuration * float32(i) / 100
		got := bounceOffset(remaining)
		if got < 0 || got > bounceAmplitude {
			t.Fatalf("bounceOffset(%v) = %v вне диапазона", remaining, got)
		}
		maxSeen = max(maxSeen, got)
	}
	if maxSeen < bounceAmplitude*0.5 {
		t.Errorf("прыжок слишком слабый: максимум %v", maxSeen)
	}
}

func TestIconShiftX(t *testing.T) {
	m := testMetrics(3)
	if got := iconShiftX(m, m.base); got != 0 {
		t.Errorf("в покое вынос %v, хотели 0", got)
	}
	if got := iconShiftX(m, m.base-5); got != 0 {
		t.Errorf("меньше базового вынос %v, хотели 0", got)
	}
	approx(t, "вынос при росте", iconShiftX(m, m.base+20), 20*zoomShift)
}

func TestClampSize(t *testing.T) {
	if got := clampSize(10, 48, 112); got != 48 {
		t.Errorf("clampSize(10) = %v, хотели 48", got)
	}
	if got := clampSize(200, 48, 112); got != 112 {
		t.Errorf("clampSize(200) = %v, хотели 112", got)
	}
	if got := clampSize(80, 48, 112); got != 80 {
		t.Errorf("clampSize(80) = %v, хотели 80", got)
	}
}
