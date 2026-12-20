// Package config хранит настройки FairyDock: значения по умолчанию,
// чтение и запись config.json и операции со списком приложений дока.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// AppName — имя каталога с настройками внутри каталога конфигурации пользователя.
	AppName = "FairyDock"
	// FileName — имя файла настроек.
	FileName = "config.json"
	// Version — версия формата файла настроек, которую понимает программа.
	Version = 1

	ThemeDark  = "dark"
	ThemeLight = "light"
)

// Item — закреплённый на доке файл, ярлык или папка.
type Item struct {
	// Path — путь к файлу или папке.
	Path string `json:"path"`
	// Title — подпись на доке. Пустое значение означает «имя файла без расширения».
	Title string `json:"title,omitempty"`
}

// DisplayTitle возвращает подпись элемента: Title или имя файла без расширения.
func (i Item) DisplayTitle() string {
	if t := strings.TrimSpace(i.Title); t != "" {
		return t
	}
	base := filepath.Base(i.Path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// Config — все настройки дока.
type Config struct {
	// Version — версия формата; сейчас всегда Version.
	Version int `json:"version"`
	// IconSize — размер иконки без увеличения в логических пикселях.
	IconSize float32 `json:"iconSize"`
	// ZoomSize — максимальный размер иконки под курсором в логических пикселях.
	ZoomSize float32 `json:"zoomSize"`
	// ZoomWidth — радиус зоны увеличения в шагах иконок (0.5–3).
	ZoomWidth float32 `json:"zoomWidth"`
	// ZoomDurationMs — длительность анимации увеличения в миллисекундах.
	ZoomDurationMs int `json:"zoomDurationMs"`
	// Padding — отступ иконок от краёв панели в логических пикселях.
	Padding float32 `json:"padding"`
	// Spacing — промежуток между иконками в покое в логических пикселях.
	Spacing float32 `json:"spacing"`
	// HideDelayMs — задержка перед скрытием после ухода курсора, миллисекунды.
	// 0 — прятать сразу.
	HideDelayMs int `json:"hideDelayMs"`
	// Theme — тема панели: "dark" или "light".
	Theme string `json:"theme"`
	// Autostart — запускать FairyDock при входе в Windows.
	Autostart bool `json:"autostart"`
	// Items — закреплённые приложения сверху вниз.
	Items []Item `json:"items"`
}

// Default возвращает настройки по умолчанию: иконки 64–120 px, промежуток
// между иконками 4 px, зона увеличения 1.5, анимация 50 мс.
func Default() *Config {
	return &Config{
		Version:        Version,
		IconSize:       64,
		ZoomSize:       120,
		ZoomWidth:      1.5,
		ZoomDurationMs: 50,
		Padding:        8,
		Spacing:        4,
		HideDelayMs:    300,
		Theme:          ThemeDark,
		Items:          []Item{},
	}
}

// Normalize приводит настройки к допустимым значениям и чистит список элементов:
// убирает пустые пути и дубликаты (без учёта регистра).
func (c *Config) Normalize() {
	c.Version = Version
	c.IconSize = clamp(c.IconSize, 16, 256)
	c.ZoomSize = clamp(c.ZoomSize, 16, 256)
	c.ZoomWidth = clamp(c.ZoomWidth, 0.5, 3)
	c.ZoomDurationMs = clampInt(c.ZoomDurationMs, 30, 2000)
	c.Padding = clamp(c.Padding, 0, 32)
	c.Spacing = clamp(c.Spacing, 0, 32)
	c.HideDelayMs = clampInt(c.HideDelayMs, 0, 5000)
	if c.Theme != ThemeLight {
		c.Theme = ThemeDark
	}

	items := make([]Item, 0, len(c.Items))
	for _, it := range c.Items {
		it.Path = filepath.Clean(strings.TrimSpace(it.Path))
		it.Title = strings.TrimSpace(it.Title)
		if it.Path == "" || it.Path == "." {
			continue
		}
		dup := slices.ContainsFunc(items, func(x Item) bool {
			return strings.EqualFold(x.Path, it.Path)
		})
		if dup {
			continue
		}
		items = append(items, it)
	}
	c.Items = items
}

// Dir возвращает каталог настроек пользователя: %APPDATA%\FairyDock.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("каталог конфигурации пользователя: %w", err)
	}
	return filepath.Join(base, AppName), nil
}

// Load читает настройки из path. Если файла ещё нет, создаёт его со значениями
// по умолчанию. Ошибка разбора JSON возвращается без перезаписи файла.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg := Default()
		if err := Save(path, cfg); err != nil {
			return nil, err
		}
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("чтение %s: %w", path, err)
	}

	// Разбираем поверх значений по умолчанию: поля, которых нет в файле,
	// остаются со значениями по умолчанию.
	cfg := Default()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("разбор %s: %w", path, err)
	}
	if cfg.Version > Version {
		return nil, fmt.Errorf("разбор %s: версия формата %d новее поддерживаемой %d", path, cfg.Version, Version)
	}
	cfg.Normalize()
	return cfg, nil
}

// Save записывает настройки в path: сначала во временный файл, затем
// переименовывает его, чтобы config.json не остался записанным наполовину.
func Save(path string, c *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("каталог настроек: %w", err)
	}
	// Сохраняем нормализованную копию, чтобы в файл не попали значения вне
	// диапазонов и устаревшая версия формата.
	cp := *c
	cp.Normalize()
	data, err := json.MarshalIndent(&cp, "", "  ")
	if err != nil {
		return fmt.Errorf("сериализация настроек: %w", err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("запись %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("замена %s: %w", path, err)
	}
	return nil
}

// IndexOf возвращает индекс элемента с данным путём или -1. Пути сравниваются
// без учёта регистра, как принято в Windows.
func (c *Config) IndexOf(path string) int {
	clean := filepath.Clean(path)
	return slices.IndexFunc(c.Items, func(it Item) bool {
		return strings.EqualFold(it.Path, clean)
	})
}

// Add вставляет элемент с путём path на позицию at (0 — в начало,
// len(Items) — в конец); позиция вне диапазона прижимается к ближайшему краю.
// Возвращает добавленный элемент и true. Если путь пустой или уже есть на
// доке — false.
func (c *Config) Add(path string, at int) (Item, bool) {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." || c.IndexOf(clean) >= 0 {
		return Item{}, false
	}
	it := Item{Path: clean}
	at = clampInt(at, 0, len(c.Items))
	c.Items = slices.Insert(c.Items, at, it)
	return it, true
}

// RemoveAt удаляет элемент по индексу. Возвращает false, если индекса нет.
func (c *Config) RemoveAt(i int) bool {
	if i < 0 || i >= len(c.Items) {
		return false
	}
	c.Items = slices.Delete(c.Items, i, i+1)
	return true
}

// Move переносит элемент с позиции from на позицию to в итоговом списке.
// Возвращает новый индекс элемента (или from, если from вне диапазона).
func (c *Config) Move(from, to int) int {
	n := len(c.Items)
	if from < 0 || from >= n {
		return from
	}
	to = clampInt(to, 0, n-1)
	if to == from {
		return from
	}
	it := c.Items[from]
	c.Items = slices.Delete(c.Items, from, from+1)
	c.Items = slices.Insert(c.Items, to, it)
	return to
}

func clamp(v, lo, hi float32) float32 { return min(max(v, lo), hi) }

func clampInt(v, lo, hi int) int { return min(max(v, lo), hi) }
