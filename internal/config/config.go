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
)

// Item — закреплённое на доке приложение: исполняемый файл или ярлык.
type Item struct {
	// Path — путь к файлу .exe или .lnk.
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

// Supported сообщает, можно ли закрепить файл на доке. Поддерживаются только
// исполняемые файлы (.exe) и ярлыки (.lnk); папки и остальные файлы — нет.
func Supported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".lnk":
		return true
	default:
		return false
	}
}

// Config — все настройки дока.
type Config struct {
	// Version — версия формата; сейчас всегда Version.
	Version int `json:"version"`
	// IconSize — размер иконки без увеличения в логических пикселях.
	IconSize float32 `json:"iconSize"`
	// ZoomSize — максимальный размер иконки под курсором в логических пикселях.
	ZoomSize float32 `json:"zoomSize"`
	// ZoomWidth — ширина зоны увеличения в шагах иконок: 2 означает, что
	// увеличиваются иконка под курсором и две соседние с каждой стороны.
	ZoomWidth float32 `json:"zoomWidth"`
	// ZoomDurationMs — длительность анимации увеличения в миллисекундах.
	ZoomDurationMs int `json:"zoomDurationMs"`
	// Padding — отступ иконок от краёв панели в логических пикселях.
	Padding float32 `json:"padding"`
	// HideDelayMs — задержка перед скрытием после ухода курсора, миллисекунды.
	// 0 — прятать сразу.
	HideDelayMs int `json:"hideDelayMs"`
	// Items — закреплённые приложения сверху вниз.
	Items []Item `json:"items"`
}

// Default возвращает настройки по умолчанию. Они повторяют поведение
// RocketDock с настройками автора проекта: иконки 48–112 px, зона увеличения 2.
func Default() *Config {
	return &Config{
		Version:        Version,
		IconSize:       48,
		ZoomSize:       112,
		ZoomWidth:      2,
		ZoomDurationMs: 150,
		Padding:        8,
		HideDelayMs:    300,
		Items:          []Item{},
	}
}

// Normalize приводит настройки к допустимым значениям и чистит список элементов:
// убирает неподдерживаемые файлы, пустые пути и дубликаты (без учёта регистра).
func (c *Config) Normalize() {
	c.Version = Version
	c.IconSize = clamp(c.IconSize, 16, 128)
	c.ZoomSize = clamp(c.ZoomSize, c.IconSize, 256)
	c.ZoomWidth = clamp(c.ZoomWidth, 0.5, 6)
	c.ZoomDurationMs = clampInt(c.ZoomDurationMs, 30, 2000)
	c.Padding = clamp(c.Padding, 0, 32)
	c.HideDelayMs = clampInt(c.HideDelayMs, 0, 5000)

	items := make([]Item, 0, len(c.Items))
	for _, it := range c.Items {
		it.Path = filepath.Clean(strings.TrimSpace(it.Path))
		it.Title = strings.TrimSpace(it.Title)
		if it.Path == "" || it.Path == "." || !Supported(it.Path) {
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
// Возвращает добавленный элемент и true. Если путь не поддерживается или уже
// есть на доке — false.
func (c *Config) Add(path string, at int) (Item, bool) {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." || !Supported(clean) || c.IndexOf(clean) >= 0 {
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
