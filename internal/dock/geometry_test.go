package dock

import (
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
	// 13 иконок по 48 + отступы 8 сверху и снизу = 640; рабочая область 1392.
	approx(t, "top", top, (1392-640)/2)
	approx(t, "bottom", bottom, top+640)
	approx(t, "центр", (top+bottom)/2, 696)

	// Пустой док — квадрат со стороной base + 2*pad.
	empty := testMetrics(0)
	top, bottom = restLayout(empty)
	approx(t, "пустой: высота", bottom-top, 64)
	approx(t, "пустой: центр", (top+bottom)/2, 696)
}

func TestZoomTargets(t *testing.T) {
	m := testMetrics(13)
	restTop, _ := restLayout(m)
	cursorY := restTop + m.pad + (6+0.5)*m.base // центр седьмой иконки

	dst := make([]float32, 13)
	zoomTargets(m, restTop, cursorY, dst)

	approx(t, "под курсором", dst[6], 112)
	// Увеличиваются только три иконки: текущая и соседи вплотную.
	approx(t, "сосед сверху", dst[5], dst[7])
	if dst[6] <= dst[5] || dst[5] <= m.base {
		t.Errorf("увеличение должно спадать от иконки под курсором: %v", dst[4:9])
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
	center := restTop + m.pad + 2.5*m.base
	radius := m.zoomWidth * m.base
	zoomTargets(m, restTop, center+radius, dst)
	approx(t, "на границе радиуса", dst[2], 48)
}

func TestZoomAffectedCount(t *testing.T) {
	m := testMetrics(9)
	restTop, _ := restLayout(m)
	dst := make([]float32, 9)
	center := func(i int) float32 {
		return restTop + m.pad + (float32(i)+0.5)*m.base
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

func TestFlowLayoutAtRest(t *testing.T) {
	m := testMetrics(4)
	restTop, _ := restLayout(m)
	sizes := []float32{48, 48, 48, 48}
	fl := flowLayout(m, restTop, sizes)

	approx(t, "barTop", fl.barTop, restTop)
	approx(t, "barW", fl.barW, 64)
	approx(t, "barH", fl.barH, 4*48+16)
	for i, y := range fl.relTops {
		approx(t, "relTop", y, 8+float32(i)*48)
	}
}

func TestFlowLayoutGrowsSymmetrically(t *testing.T) {
	m := testMetrics(5)
	restTop, restBottom := restLayout(m)
	restCenter := (restTop + restBottom) / 2
	sizes := []float32{48, 60, 112, 60, 48}
	fl := flowLayout(m, restTop, sizes)

	// Высота панели равна сумме иконок и отступов, ширина окна — по самой
	// большой иконке, а центр панели остаётся на месте.
	approx(t, "barH", fl.barH, 48+60+112+60+48+16)
	approx(t, "barW", fl.barW, 112+16)
	approx(t, "центр панели", fl.barTop+fl.barH/2, restCenter)
	// Иконки идут вплотную друг к другу внутри панели.
	approx(t, "верх первой", fl.relTops[0], m.pad)
	approx(t, "низ последней", fl.relTops[len(sizes)-1]+sizes[len(sizes)-1], fl.barH-m.pad)
	for i := 1; i < len(sizes); i++ {
		prevBottom := fl.relTops[i-1] + sizes[i-1]
		approx(t, "стык иконок", fl.relTops[i], prevBottom)
	}
}

func TestFlowLayoutEmpty(t *testing.T) {
	m := testMetrics(0)
	restTop, _ := restLayout(m)
	fl := flowLayout(m, restTop, nil)
	approx(t, "barTop", fl.barTop, restTop)
	approx(t, "barW", fl.barW, m.base+2*m.pad)
	approx(t, "barH", fl.barH, m.base+2*m.pad)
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
		if got := dropIndex(c.y, iconTop, base, n); got != c.want {
			t.Errorf("dropIndex(%v) = %d, хотели %d", c.y, got, c.want)
		}
	}
	if got := dropIndex(500, iconTop, base, 0); got != 0 {
		t.Errorf("dropIndex для пустого дока = %d, хотели 0", got)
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
	d := New(nil, cfg, "")
	d.scale = 1
	d.work = win32.Rect{Right: 1000, Bottom: 1392}
	d.slideTarget = 1
	d.slide.Set([4]float32{1})
	// Окно показано в покое: 3 иконки по 48 + отступы, верх окна = верх панели.
	restTop, _ := restLayout(d.metrics())
	d.winX, d.winY = 0, int(restTop)
	d.cursorX, d.cursorY = 20, restTop+8+1.5*48 // центр второй иконки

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
	d.cursorY = restTop + 8 + 2.5*48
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

func TestClampSize(t *testing.T) {
	if got := clampSize(10, 48, 112); got != 48 {
		t.Errorf("clampSize(10) = %v, хотели 48", got)
	}
	if got := clampSize(200, 48, 112); got != 140 {
		t.Errorf("clampSize(200) = %v, хотели 140 (112*1.25)", got)
	}
	if got := clampSize(80, 48, 112); got != 80 {
		t.Errorf("clampSize(80) = %v, хотели 80", got)
	}
}
