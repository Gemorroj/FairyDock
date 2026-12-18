// Package dock — логика дока: раскладка, анимация, автоскрытие, drag&drop.
package dock

import (
	"fmt"
	"image"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
}

// dragState — состояние перетаскивания иконки внутри дока.
type dragState struct {
	idx        int     // индекс перетаскиваемого элемента
	target     int     // позиция вставки в итоговом списке (0..n-1)
	overRemove bool    // курсор в зоне удаления
	x, y       float32 // курсор в логических координатах рабочей области
	offX, offY float32 // смещение курсора от центра иконки при захвате
}

// Dock — состояние и логика дока. Всё, кроме watchCursor и iconWorker,
// выполняется на UI-потоке fairy; с горутинами связь через atomic и fairy.Go.
type Dock struct {
	w           window
	pf          platform
	extractIcon func(string) (image.Image, error)
	cfg         *config.Config
	cfgPath     string

	scale float32    // физических пикселей на логический
	work  win32.Rect // рабочая область первичного монитора, физические пиксели

	slots   []*slot
	icons   map[string]*fairy.Image // кэш иконок по пути в нижнем регистре
	pending map[string]bool         // иконки, которые ещё загружаются
	// Очередь запросов воркеру иконок не ограничена по длине, чтобы не терять
	// запросы при большом числе элементов; iconWake будит воркер.
	iconMu    sync.Mutex
	iconQueue []string
	iconWake  chan struct{}

	hoverIdx int // индекс иконки под курсором или -1

	cursorX, cursorY float32 // курсор в логических координатах рабочей области

	drag *dragState

	slideTarget float32 // 1 — док показан, 0 — спрятан
	slide       *motion.Track
	hideTimer   float32 // сколько секунд курсор вне панели
	menuOpen    bool    // открыто контекстное меню — не прячемся
	fileDrag    bool    // над окном тащат файлы из проводника

	winX, winY, winW, winH int  // применённый прямоугольник клиентской области, физ. px
	boundsPosted           bool // запрошено отложенное применение размеров окна

	ticking         atomic.Bool                    // покадровый тик запущен
	shown           atomic.Bool                    // док на экране
	activatePending atomic.Bool                    // наблюдатель уже попросил показать док
	wakePending     atomic.Bool                    // наблюдатель уже попросил разбудить тик
	zone            atomic.Pointer[activationZone] // полоса активации у края экрана

	debug bool // подробный лог кадров (переменная окружения FAIRYDOCK_DEBUG)
}

// New создаёт состояние дока для окна w и настроек cfg. Окно должно быть уже
// создано (fairy.NewWindow) и ещё не показано. Вызывать на UI-потоке.
func New(w *fairy.Window, cfg *config.Config, cfgPath string) *Dock {
	var win window
	if w != nil {
		win = w
	}
	return newDock(win, win32Platform{}, icons.Extract, cfg, cfgPath)
}

// newDock создаёт Dock с явными зависимостями; используется в тестах с
// поддельными окном и платформой.
func newDock(w window, pf platform, extract func(string) (image.Image, error), cfg *config.Config, cfgPath string) *Dock {
	d := &Dock{
		w:           w,
		pf:          pf,
		extractIcon: extract,
		cfg:         cfg,
		cfgPath:     cfgPath,
		icons:       make(map[string]*fairy.Image),
		pending:     make(map[string]bool),
		iconWake:    make(chan struct{}, 1),
		hoverIdx:    -1,
		slide:       motion.NewTrack(1, 0.001),
		debug:       os.Getenv("FAIRYDOCK_DEBUG") != "",
	}
	for _, it := range cfg.Items {
		d.slots = append(d.slots, newSlot(it, cfg.IconSize))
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
	log.Printf("старт: масштаб %.3f, рабочая область %+v", d.scale, work)

	for _, s := range d.slots {
		d.requestIcon(s.item.Path)
	}
	go d.iconWorker()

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
		n:         len(d.slots),
		workW:     float32(d.work.Width()) / d.scale,
		workH:     float32(d.work.Height()) / d.scale,
	}
}

// launch запускает приложение элемента idx так же, как двойной щелчок в проводнике.
func (d *Dock) launch(idx int) {
	if idx < 0 || idx >= len(d.slots) {
		return
	}
	d.launchPath(d.slots[idx].item.Path)
}

func (d *Dock) launchPath(path string) {
	if err := d.pf.ShellOpen(path); err != nil {
		log.Printf("запуск %q: %v", path, err)
	}
}

// menuItems — пункты контекстного меню (одинаковые для панели и иконок).
func (d *Dock) menuItems() []fairy.MenuItem {
	return []fairy.MenuItem{
		{Label: "О программе", OnClick: d.showAbout},
		{Separator: true},
		{Label: "Выход", OnClick: fairy.Quit},
	}
}

// onBarRightClick открывает меню панели.
func (d *Dock) onBarRightClick(pe fairy.PointerEvent) {
	if d.drag != nil {
		return
	}
	d.popup(pe, d.menuItems())
}

// onIconRightClick открывает меню иконки (то же, что у панели).
func (d *Dock) onIconRightClick(pe fairy.PointerEvent) {
	if d.drag != nil {
		return
	}
	d.popup(pe, d.menuItems())
}

// showAbout показывает окно «О программе».
func (d *Dock) showAbout() {
	text := fmt.Sprintf("%s %s\n\nЗамена RocketDock: панель с иконками у левого края экрана.\nGo + fairy (github.com/myparsleycat/fairy).\nНастройки: %s",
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
	d.menuOpen = true
	hwnd := d.w.HWND()
	prev := d.pf.ForegroundWindow()
	d.pf.SetForegroundWindow(hwnd)
	defer func() {
		d.menuOpen = false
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
		log.Printf("контекстное меню: %v", err)
	}
}

// addItem добавляет приложение в настройки и на док на позицию at.
// Возвращает false, если файл не поддерживается или уже есть на доке.
func (d *Dock) addItem(path string, at int) bool {
	it, ok := d.cfg.Add(path, at)
	if !ok {
		return false
	}
	d.insertSlot(at, it)
	return true
}

// insertSlot вставляет элемент в рантайм-списки на позицию at и запускает
// загрузку его иконки.
func (d *Dock) insertSlot(at int, it config.Item) {
	s := newSlot(it, d.cfg.IconSize)
	s.icon = d.icons[iconKey(it.Path)]
	d.slots = slices.Insert(d.slots, at, s)
	if d.hoverIdx >= at {
		d.hoverIdx++
	}
	d.requestIcon(it.Path)
}

// removeSlot удаляет элемент с позиции i из настроек и рантайм-списков.
func (d *Dock) removeSlot(i int) bool {
	if i < 0 || i >= len(d.slots) {
		return false
	}
	key := iconKey(d.slots[i].item.Path)
	d.cfg.RemoveAt(i)
	d.slots = slices.Delete(d.slots, i, i+1)
	switch {
	case d.hoverIdx == i:
		d.hoverIdx = -1
	case d.hoverIdx > i:
		d.hoverIdx--
	}
	d.evictIcon(key)
	return true
}

// moveSlot переносит элемент с позиции from на позицию to в итоговом списке.
// Возвращает новый индекс элемента.
func (d *Dock) moveSlot(from, to int) int {
	newIdx := d.cfg.Move(from, to)
	if newIdx == from {
		return from
	}
	s := d.slots[from]
	d.slots = slices.Delete(d.slots, from, from+1)
	d.slots = slices.Insert(d.slots, newIdx, s)
	d.hoverIdx = -1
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
		log.Printf("сохранение настроек: %v", err)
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

// iconKey нормализует путь для использования как ключ кэша иконок.
func iconKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

// requestIcon ставит путь в очередь на извлечение значка, если его ещё нет в
// кэше и он не загружается. Вызывать на UI-потоке.
func (d *Dock) requestIcon(path string) {
	key := iconKey(path)
	if _, ok := d.icons[key]; ok {
		return
	}
	if d.pending[key] {
		return
	}
	d.pending[key] = true
	d.iconMu.Lock()
	d.iconQueue = append(d.iconQueue, path)
	d.iconMu.Unlock()
	select {
	case d.iconWake <- struct{}{}:
	default:
	}
}

// nextIconRequest забирает следующий путь из очереди воркера.
func (d *Dock) nextIconRequest() (string, bool) {
	d.iconMu.Lock()
	defer d.iconMu.Unlock()
	if len(d.iconQueue) == 0 {
		return "", false
	}
	path := d.iconQueue[0]
	copy(d.iconQueue, d.iconQueue[1:])
	d.iconQueue = d.iconQueue[:len(d.iconQueue)-1]
	return path, true
}

// iconWorker последовательно извлекает значки в фоне, чтобы UI-поток дока
// не ждал чтения файлов.
func (d *Dock) iconWorker() {
	for {
		path, ok := d.nextIconRequest()
		if !ok {
			<-d.iconWake
			continue
		}
		img, err := d.extractIcon(path)
		if err != nil {
			log.Printf("значок %q: %v", path, err)
			img = nil
		}
		p, result := path, img
		fairy.Go(func() { d.setIcon(p, result) })
	}
}

// setIcon вызывается на UI-потоке, когда воркер закончил извлечение значка.
// Если значок извлечь не удалось (img == nil), элемент остаётся с заглушкой —
// квадратом с первой буквой названия.
func (d *Dock) setIcon(path string, img image.Image) {
	key := iconKey(path)
	delete(d.pending, key)
	if img == nil {
		return
	}
	if _, ok := d.icons[key]; ok {
		return
	}
	used := false
	for _, s := range d.slots {
		if iconKey(s.item.Path) == key {
			used = true
			break
		}
	}
	if !used {
		d.trimIfIdle()
		return
	}
	fi := fairy.NewImage(img)
	d.icons[key] = fi
	for _, s := range d.slots {
		if iconKey(s.item.Path) == key {
			s.icon = fi
		}
	}
	d.w.Update()
	d.trimIfIdle()
}

// evictIcon удаляет значок из кэша, если на него больше не ссылается ни один
// элемент дока.
func (d *Dock) evictIcon(key string) {
	if _, ok := d.icons[key]; !ok {
		return
	}
	for _, s := range d.slots {
		if iconKey(s.item.Path) == key {
			return
		}
	}
	delete(d.icons, key)
}

// trimIfIdle возвращает системе освободившиеся страницы, когда все значки уже
// загружены.
func (d *Dock) trimIfIdle() {
	if len(d.pending) == 0 && len(d.icons) > 0 {
		d.pf.TrimWorkingSet()
	}
}
