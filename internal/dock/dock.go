// Package dock — логика дока: раскладка, анимация, автоскрытие, drag&drop.
package dock

import (
	"fmt"
	"image"
	"log/slog"
	"math"
	"os"
	"sync/atomic"
	"time"

	"github.com/myparsleycat/fairy"
	"github.com/myparsleycat/fairy/motion"

	"github.com/Gemorroj/FairyDock/internal/config"
	"github.com/Gemorroj/FairyDock/internal/icons"
	"github.com/Gemorroj/FairyDock/internal/win32"
)

const (
	// appName и appVersion — название и версия для окна «О программе».
	appName    = config.AppName
	appVersion = "0.1.0"
	// slideDuration — длительность выезда и уезда панели, секунды.
	slideDuration = 0.16
	// zoomBounce — упругость пружины увеличения (0 — без перелёта).
	zoomBounce = 0.15
	// edgeZoneWidth — ширина полосы активации у левого края экрана, логические px.
	edgeZoneWidth = 2
	// watchInterval — период опроса курсора наблюдателем.
	watchInterval = 15 * time.Millisecond
)

// slot — элемент дока во время работы: настройки, иконка, анимация размера
// и целевой размер иконки в логических px.
type slot struct {
	item   config.Item
	icon   *fairy.Image
	size   *motion.Track // один компонент: текущий размер иконки в логических px
	target float32       // желаемый размер иконки в логических px
	bounce float32       // оставшееся время прыжка после клика, секунды
}

// dragState — состояние перетаскивания иконки внутри дока.
type dragState struct {
	idx        int       // индекс перетаскиваемого элемента
	target     int       // позиция вставки в итоговом списке (0..n-1)
	overRemove bool      // курсор в зоне удаления
	x, y       float32   // курсор в логических координатах рабочей области
	offX, offY float32   // смещение курсора от центра иконки при захвате
	size       float32   // размер перетаскиваемой иконки (как при захвате)
	ys         []float32 // сглаженные Y остальных иконок (координаты рабочей области)
	gap        float32   // высота промежутка под перетаскиваемую иконку
	slideW     float32   // ширина обычного окна для пересчёта выезда панели
}

// ghostState — иконка, рассыпающаяся после удаления перетаскиванием.
type ghostState struct {
	icon *fairy.Image
	x, y float32 // центр в координатах рабочей области
	size float32
	time float32 // оставшееся время анимации, секунды
}

// Dock — состояние и логика дока. Всё, кроме watchCursor и воркера значков
// (iconStore), выполняется на UI-потоке fairy; с горутинами связь через
// atomic и fairy.Go.
type Dock struct {
	w   window
	pf  platform
	cfg *config.Config
	log *slog.Logger // component=dock
	// dragLog — отдельный неймспейс для отладочных записей перетаскивания.
	dragLog *slog.Logger // component=drag
	// cfgPath — путь к config.json для сохранения изменений списка.
	cfgPath string

	scale   float32    // физических пикселей на логический
	work    win32.Rect // рабочая область первичного монитора, физические пиксели
	exePath string     // путь к исполняемому файлу для автозагрузки

	items *itemList
	icons *iconStore

	hoverIdx  int       // индекс иконки под курсором или -1
	dragMoved bool      // курсор перетаскивания сдвинулся с прошлого кадра
	zoomBuf   []float32 // переиспользуемый буфер целевых размеров иконок

	cursorX, cursorY float32 // курсор в логических координатах рабочей области

	drag     *dragState
	ghost    *ghostState
	overlay  overlayState
	settings window // отдельное окно настроек панели

	slideTarget float32 // 1 — док показан, 0 — спрятан
	slide       *motion.Track
	hideTimer   float32 // сколько секунд курсор вне панели
	modalOpen   bool    // открыт нативный модальный цикл: кадры стоят, чтобы док не перекрыл меню
	pinned      bool    // док закреплён на виду (открыто окно настроек)

	file fileDropState // предпросмотр вставки файлов из проводника

	winX, winY, winW, winH int  // применённый прямоугольник клиентской области, физ. px
	boundsPosted           bool // запрошено отложенное применение размеров окна

	ticking         atomic.Bool                    // покадровый тик запущен
	shown           atomic.Bool                    // док на экране
	activatePending atomic.Bool                    // наблюдатель уже попросил показать док
	wakePending     atomic.Bool                    // наблюдатель уже попросил разбудить тик
	zone            atomic.Pointer[activationZone] // полоса активации у края экрана
}

// New создаёт состояние дока для окна w и настроек cfg. Окно должно быть уже
// создано (fairy.NewWindow) и ещё не показано. Вызывать на UI-потоке.
func New(w *fairy.Window, cfg *config.Config, cfgPath string, logger *slog.Logger) *Dock {
	var win window
	if w != nil {
		win = w
	}
	return newDock(win, win32Platform{}, icons.Extract, cfg, cfgPath, logger)
}

// SetOverlay задаёт небольшое вспомогательное окно для перетаскиваемой
// иконки и её рассыпания при удалении. Без него основной док разворачивался
// бы на весь экран при перетаскивании и мигал на смене размера.
func (d *Dock) SetOverlay(w *fairy.Window) {
	if w == nil {
		d.overlay.win = nil
		return
	}
	d.overlay.win = w
}

// SetSettings задаёт отдельное окно настроек панели.
func (d *Dock) SetSettings(w *fairy.Window) {
	if w == nil {
		d.settings = nil
		return
	}
	d.settings = w
}

// pinShown закрепляет док на виду и показывает его: пока закрепление не
// снято, таймер автоскрытия не запускается.
func (d *Dock) pinShown() {
	d.pinned = true
	d.reveal()
}

// releasePinned снимает закрепление и возобновляет отсчёт автоскрытия.
func (d *Dock) releasePinned() {
	if !d.pinned {
		return
	}
	d.pinned = false
	d.hideTimer = 0
	if d.shown.Load() {
		d.ensureTicker()
	}
}

// showSettings открывает окно настроек панели и закрепляет док на виду.
func (d *Dock) showSettings() {
	if d.settings == nil {
		return
	}
	d.pinShown()
	d.settings.Show()
	d.settings.Update()
}

// CloseSettings сохраняет настройки, скрывает окно настроек и снимает
// закрепление дока. Вызывать на UI-потоке (в том числе из OnClose окна
// настроек).
func (d *Dock) CloseSettings() {
	d.saveConfig()
	if d.settings != nil {
		d.settings.Hide()
	}
	d.releasePinned()
}

// newDock создаёт Dock с явными зависимостями; используется в тестах с
// поддельными окном и платформой.
func newDock(w window, pf platform, extract func(string) (image.Image, error), cfg *config.Config, cfgPath string, logger *slog.Logger) *Dock {
	if logger == nil {
		logger = slog.Default()
	}
	icons := newIconStore(extract, logger.With("component", "icons"))
	d := &Dock{
		w:        w,
		pf:       pf,
		cfg:      cfg,
		log:      logger.With("component", "dock"),
		dragLog:  logger.With("component", "drag"),
		cfgPath:  cfgPath,
		items:    newItemList(cfg, icons),
		icons:    icons,
		hoverIdx: -1,
		slide:    motion.NewTrack(1, 0.001),
	}
	d.slide.Set([4]float32{0})
	return d
}

// newSlot создаёт элемент дока с иконкой базового размера.
func newSlot(it config.Item, base float32) *slot {
	tr := motion.NewTrack(1, 0.02)
	tr.Set([4]float32{base})
	return &slot{item: it, size: tr, target: base}
}

// Start готовит окно к работе: считает геометрию, ставит окно за левый край
// экрана, показывает его без активации и запускает слежение за курсором.
// Вызывать на UI-потоке после fairy.NewWindow и win32.DockWindowStyle.
func (d *Dock) Start() error {
	d.scale = d.w.Scale()
	if d.scale <= 0 {
		d.scale = 1
	}
	work, err := d.pf.WorkArea()
	if err != nil {
		return err
	}
	d.work = work
	if exe, err := os.Executable(); err == nil {
		d.exePath = exe
	}
	d.log.Info("старт", "scale", d.scale, "work", work)
	if d.overlay.win != nil {
		d.initOverlay()
	}

	for _, s := range d.items.slots {
		d.icons.request(s.item.Path)
	}
	d.icons.start(d.onIconLoaded)

	d.updateZone()
	d.applyBoundsNow()
	d.pf.ShowNoActivate(d.w.HWND())
	go d.watchCursor()
	return nil
}

// Peek показывает док при повторном запуске программы. Вызывать на UI-потоке.
func (d *Dock) Peek() { d.reveal() }

// metrics собирает параметры раскладки из настроек и размера рабочей области.
func (d *Dock) metrics() metrics {
	return metrics{
		base:      d.cfg.IconSize,
		zoom:      d.cfg.ZoomSize,
		zoomWidth: d.cfg.ZoomWidth,
		pad:       d.cfg.Padding,
		spacing:   d.cfg.Spacing,
		n:         len(d.items.slots),
		workW:     float32(d.work.Width()) / d.scale,
		workH:     float32(d.work.Height()) / d.scale,
	}
}

// launch запускает приложение элемента idx так же, как двойной щелчок в проводнике,
// и запускает визуальный отклик — прыжок иконки.
func (d *Dock) launch(idx int) {
	if idx < 0 || idx >= len(d.items.slots) {
		return
	}
	s := d.items.slots[idx]
	d.launchPath(s.item.Path)
	s.bounce = bounceDuration
	d.ensureTicker()
}

func (d *Dock) launchPath(path string) {
	if err := d.pf.ShellOpen(path); err != nil {
		d.log.Error("запуск", "path", path, "err", err)
	}
}

// menuItems — пункты контекстного меню (одинаковые для панели и иконок).
func (d *Dock) menuItems() []fairy.MenuItem {
	return []fairy.MenuItem{
		{Label: "Настройки…", OnClick: d.showSettings},
		{Label: "О программе", OnClick: d.showAbout},
		{Separator: true},
		{Label: "Выход", OnClick: fairy.Quit},
	}
}

// onRightClick открывает контекстное меню панели или иконки.
func (d *Dock) onRightClick(pe fairy.PointerEvent) {
	if d.drag != nil {
		return
	}
	d.popup(pe, d.menuItems())
}

// showAbout показывает окно «О программе».
func (d *Dock) showAbout() {
	text := fmt.Sprintf("%s %s\n\nПанель с иконками у левого края экрана.\nGo + fairy (github.com/myparsleycat/fairy).\nНастройки: %s",
		appName, appVersion, d.cfgPath)
	d.pf.InfoBox(d.w.HWND(), appName+" "+appVersion, text)
}

// popup показывает нативное контекстное меню.
//
// Окно дока не активируется кликами (WS_EX_NOACTIVATE), а нативное меню
// закрывается кликом снаружи, только если его окно-владелец на переднем плане;
// поэтому перед показом временно делаем окно активным, а после — возвращаем
// фокус прежнему окну, если пользователь не переключился сам.
func (d *Dock) popup(pe fairy.PointerEvent, items []fairy.MenuItem) {
	d.modalOpen = true
	hwnd := d.w.HWND()
	prev := d.pf.ForegroundWindow()
	d.pf.SetForegroundWindow(hwnd)
	defer func() {
		d.modalOpen = false
		d.hideTimer = 0
		if d.pf.ForegroundWindow() == hwnd && prev != 0 && prev != hwnd {
			d.pf.SetForegroundWindow(prev)
		}
		// Пока меню было открыто, тик стоял; после закрытия курсор мог
		// сдвинуться — перезапускаем, чтобы пересчитать наведение/скрытие.
		if d.shown.Load() {
			d.ensureTicker()
		}
	}()
	if err := d.w.PopupMenu(pe.X, pe.Y, items); err != nil {
		d.log.Error("контекстное меню", "err", err)
	}
}

// addItem добавляет элемент в настройки и на док на позицию at.
// Возвращает false, если путь пустой или уже есть на доке.
func (d *Dock) addItem(path string, at int) bool {
	at, ok := d.items.add(path, at)
	if !ok {
		return false
	}
	if d.hoverIdx >= at {
		d.hoverIdx++
	}
	return true
}

// removeSlot удаляет элемент с позиции i из настроек и рантайм-списков.
func (d *Dock) removeSlot(i int) bool {
	if !d.items.remove(i) {
		return false
	}
	switch {
	case d.hoverIdx == i:
		d.hoverIdx = -1
	case d.hoverIdx > i:
		d.hoverIdx--
	}
	return true
}

// moveSlot переносит элемент с позиции from на позицию to в итоговом списке.
// Возвращает новый индекс элемента.
func (d *Dock) moveSlot(from, to int) int {
	newIdx := d.items.move(from, to)
	if newIdx != from {
		d.hoverIdx = -1
	}
	return newIdx
}

// afterItemsChanged сохраняет настройки и обновляет всё, что зависит от
// списка элементов: зону активации, раскладку и размер окна. Вызывать на
// UI-потоке из обработчиков событий (не из frameTick).
func (d *Dock) afterItemsChanged() {
	d.saveConfig()
	d.updateZone()
	d.hideTimer = 0
	d.w.Update()
	d.applyBoundsNow()
}

// saveConfig записывает настройки на диск. Ошибка не роняет док: следующие
// изменения попробуют сохранить файл ещё раз.
func (d *Dock) saveConfig() {
	if err := config.Save(d.cfgPath, d.cfg); err != nil {
		d.log.Error("сохранение настроек", "err", err)
	}
}

// updateZone пересчитывает полосу активации у левого края экрана по текущему
// числу элементов (высота панели в покое зависит от их количества).
func (d *Dock) updateZone() {
	m := d.metrics()
	top, bottom := restLayout(m)
	d.zone.Store(&activationZone{
		left:   d.work.Left,
		right:  d.work.Left + int(math.Round(float64(edgeZoneWidth*d.scale))),
		top:    d.work.Top + int(math.Round(float64((top-hoverMargin)*d.scale))),
		bottom: d.work.Top + int(math.Round(float64((bottom+hoverMargin)*d.scale))),
	})
}

// --- Иконки ---------------------------------------------------------------

// onIconLoaded вызывается на UI-потоке, когда воркер закончил извлечение
// значка. Если значок извлечь не удалось (img == nil) или элемент уже удалён,
// слот остаётся с заглушкой — квадратом с первой буквой названия.
func (d *Dock) onIconLoaded(path string, img image.Image) {
	key := iconKey(path)
	if img == nil || d.icons.has(key) || !d.items.usesIcon(key) {
		d.trimIfIdle()
		return
	}
	fi := fairy.NewImage(img)
	d.icons.put(key, fi)
	for _, s := range d.items.slots {
		if iconKey(s.item.Path) == key {
			s.icon = fi
		}
	}
	d.w.Update()
	d.trimIfIdle()
}

// trimIfIdle возвращает системе освободившиеся страницы, когда все значки уже
// загружены.
func (d *Dock) trimIfIdle() {
	if d.icons.idle() {
		d.pf.TrimWorkingSet()
	}
}
