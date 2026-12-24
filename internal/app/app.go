// Package app собирает FairyDock: настройки, окно fairy и док.
package app

import (
	_ "embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/myparsleycat/fairy"
	"github.com/myparsleycat/fairy/kit"

	"github.com/Gemorroj/FairyDock/internal/config"
	"github.com/Gemorroj/FairyDock/internal/dock"
	"github.com/Gemorroj/FairyDock/internal/win32"
)

//go:embed icon.png
var appIcon []byte

// instanceID — идентификатор единственного экземпляра приложения.
const instanceID = "com.gemorroj.fairydock"

// Run запускает FairyDock и блокирует поток до выхода из программы.
func Run() (err error) {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("каталог настроек %s: %w", dir, err)
	}
	logger, closeLog := setupLog(dir)
	defer func() {
		if err != nil {
			logger.Error("ошибка запуска", "err", err)
		}
		closeLog()
	}()

	cfgPath := filepath.Join(dir, config.FileName)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}

	var d *dock.Dock

	// Повторный запуск программы не открывает второе окно, а показывает уже
	// работающий док (см. onLaunch ниже).
	first, err := fairy.SingleInstance(instanceID, func(fairy.Launch) {
		fairy.Go(func() {
			if d != nil {
				d.Peek()
			}
		})
	})
	if err != nil {
		return fmt.Errorf("single instance: %w", err)
	}
	if !first {
		return nil
	}

	err = fairy.Main(func() error {
		if cfg.Theme == config.ThemeLight {
			kit.Use(kit.Light())
		} else {
			kit.Use(kit.Dark())
		}
		w, err := fairy.NewWindow(fairy.Options{
			Title:       config.AppName,
			Width:       200,
			Height:      600,
			Frameless:   true,
			Transparent: true,
			StartHidden: true,
			Background:  fairy.Transparent,
			View: func(cx *fairy.Cx) *fairy.El {
				// Первый кадр fairy рисует ещё в NewWindow, до создания дока.
				if d == nil {
					return fairy.Box()
				}
				return d.View(cx)
			},
		})
		if err != nil {
			return fmt.Errorf("окно дока: %w", err)
		}
		// Небольшое прозрачное окно-оверлей рисует перетаскиваемую иконку и
		// её рассыпание при удалении, чтобы основной док не менял размер.
		overlay, err := fairy.NewWindow(fairy.Options{
			Title:       config.AppName,
			Width:       200,
			Height:      600,
			Frameless:   true,
			Transparent: true,
			StartHidden: true,
			Background:  fairy.Transparent,
			View: func(cx *fairy.Cx) *fairy.El {
				if d == nil {
					return fairy.Box()
				}
				return d.OverlayView(cx)
			},
		})
		if err != nil {
			return fmt.Errorf("окно перетаскивания: %w", err)
		}
		theme := kit.T()
		settings, err := fairy.NewWindow(fairy.Options{
			Title:       config.AppName + " — настройки",
			Icon:        appIcon,
			Width:       500,
			Height:      560,
			MinWidth:    440,
			MinHeight:   500,
			Dark:        cfg.Theme != config.ThemeLight,
			Background:  theme.Background,
			TextColor:   theme.Foreground,
			StartHidden: true,
			View: func(cx *fairy.Cx) *fairy.El {
				if d == nil {
					return fairy.Box().Fill(kit.T().Background)
				}
				return d.SettingsView(cx)
			},
			OnClose: func() bool {
				if d != nil {
					d.CloseSettings()
				}
				return false
			},
		})
		if err != nil {
			return fmt.Errorf("окно настроек: %w", err)
		}
		// Стиль окон дока меняем, пока они скрыты: иначе кнопка на панели
		// задач могла бы успеть появиться.
		if err := win32.DockWindowStyle(w.HWND()); err != nil {
			return err
		}
		if err := win32.DockWindowStyle(overlay.HWND()); err != nil {
			return fmt.Errorf("стиль окна перетаскивания: %w", err)
		}
		d = dock.New(w, cfg, cfgPath, logger)
		d.SetOverlay(overlay)
		d.SetSettings(settings)
		if err := d.Start(); err != nil {
			return fmt.Errorf("запуск дока: %w", err)
		}
		return nil
	})
	if err != nil {
		// Программа не дошла до UI — отпускаем единственный экземпляр, чтобы
		// следующий запуск не ждал завершения этого процесса.
		fairy.ReleaseSingleInstance()
	}
	return err
}

// setupLog направляет лог в %APPDATA%\FairyDock\fairydock.log: у GUI-программы
// нет консоли, а ошибки запуска и загрузки значков стоит сохранять. Файл
// перезаписывается при каждом старте. FAIRYDOCK_DEBUG=1 включает отладочные
// записи. Возвращает логгер и функцию, закрывающую файл.
func setupLog(dir string) (logger *slog.Logger, closeLog func()) {
	level := slog.LevelInfo
	if os.Getenv("FAIRYDOCK_DEBUG") != "" {
		level = slog.LevelDebug
	}
	opts := &slog.HandlerOptions{Level: level}
	f, err := os.OpenFile(filepath.Join(dir, "fairydock.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, opts))
		logger.Error("лог-файл недоступен", "err", err)
		return logger, func() {}
	}
	logger = slog.New(slog.NewTextHandler(f, opts))
	return logger, func() {
		_ = f.Close()
	}
}
