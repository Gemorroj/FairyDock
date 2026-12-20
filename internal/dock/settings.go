package dock

import (
	"fmt"
	"log"
	"os"

	"github.com/myparsleycat/fairy"
	"github.com/myparsleycat/fairy/kit"

	"github.com/Gemorroj/FairyDock/internal/config"
)

// SettingsView строит окно настроек панели. Изменения применяются сразу;
// на диск они записываются при закрытии окна.
func (d *Dock) SettingsView(cx *fairy.Cx) *fairy.El {
	t := kit.T()

	row := func(label, value string, control *fairy.El) *fairy.El {
		control.Label(label)
		return fairy.Row(
			fairy.Text(label).W(195).NoWrap().Color(t.Foreground),
			control.Grow(1),
			fairy.Text(value).W(76).NoWrap().TextAlign(fairy.TextEnd).Color(t.MutedForeground),
		).Gap(12).Align(fairy.Center)
	}

	themeRow := fairy.Row(
		fairy.Text("Тема").W(195).NoWrap().Color(t.Foreground),
		kit.Segmented(d.cfg.Theme, []kit.Item{
			{Value: config.ThemeDark, Label: "Тёмная"},
			{Value: config.ThemeLight, Label: "Светлая"},
		}, func(v string) {
			d.cfg.Theme = v
			d.applySettings()
			d.applyTheme()
		}),
		fairy.Box().Grow(1),
	).Gap(12).Align(fairy.Center)

	autostartRow := fairy.Row(
		fairy.Text("Автозагрузка").W(195).NoWrap().Color(t.Foreground).
			Tooltip("Запускать FairyDock при входе в Windows"),
		kit.Switch(d.cfg.Autostart, d.setAutostart, kit.Label("Автозагрузка")),
		fairy.Box().Grow(1),
	).Gap(12).Align(fairy.Center)

	rows := []*fairy.El{
		themeRow,
		autostartRow,
		row("Размер иконки", fmt.Sprintf("%.0f px", d.cfg.IconSize),
			kit.Slider(float64(d.cfg.IconSize), 16, 256, 1, func(v float64) {
				d.cfg.IconSize = float32(v)
				d.applySettings()
			})),
		row("Размер при увеличении", fmt.Sprintf("%.0f px", d.cfg.ZoomSize),
			kit.Slider(float64(d.cfg.ZoomSize), 16, 256, 1, func(v float64) {
				d.cfg.ZoomSize = float32(v)
				d.applySettings()
			})),
		row("Зона увеличения", fmt.Sprintf("%.1f", d.cfg.ZoomWidth),
			kit.Slider(float64(d.cfg.ZoomWidth), 0.5, 3.0, 0.1, func(v float64) {
				d.cfg.ZoomWidth = float32(v)
				d.applySettings()
			})),
		row("Длительность увеличения", fmt.Sprintf("%d мс", d.cfg.ZoomDurationMs),
			kit.Slider(float64(d.cfg.ZoomDurationMs), 30, 2000, 10, func(v float64) {
				d.cfg.ZoomDurationMs = int(v)
				d.applySettings()
			})),
		row("Отступ от краёв", fmt.Sprintf("%.0f px", d.cfg.Padding),
			kit.Slider(float64(d.cfg.Padding), 0, 32, 1, func(v float64) {
				d.cfg.Padding = float32(v)
				d.applySettings()
			})),
		row("Интервал между иконками", fmt.Sprintf("%.0f px", d.cfg.Spacing),
			kit.Slider(float64(d.cfg.Spacing), 0, 32, 1, func(v float64) {
				d.cfg.Spacing = float32(v)
				d.applySettings()
			})),
		row("Задержка скрытия", fmt.Sprintf("%d мс", d.cfg.HideDelayMs),
			kit.Slider(float64(d.cfg.HideDelayMs), 0, 5000, 50, func(v float64) {
				d.cfg.HideDelayMs = int(v)
				d.applySettings()
			})),
	}

	return fairy.Col(
		fairy.Col(
			fairy.Text("Настройки панели").FontSize(22).SemiBold().Color(t.Foreground),
			fairy.Text("Изменения применяются сразу и сохраняются при закрытии окна.").
				FontSize(13).Color(t.MutedForeground),
		).Gap(6),
		fairy.Col(rows...).Gap(14).MarginEdges(0, 0, 6, 0),
		fairy.Box().Grow(1),
		fairy.Row(
			kit.Button("Сбросить", func() {
				d.resetSettings()
				if d.settings != nil {
					d.settings.Update()
				}
			}, kit.Outline),
			fairy.Box().Grow(1),
			kit.Button("Готово", d.CloseSettings),
		).Gap(8).Align(fairy.Center),
	).WFull().HFull().Gap(20).Pad(24).Fill(t.Background)
}

// setAutostart включает или выключает запуск при входе в Windows.
func (d *Dock) setAutostart(on bool) {
	path := d.exePath
	if path == "" {
		path, _ = os.Executable()
		d.exePath = path
	}
	if err := d.pf.SetAutostart(on, path); err != nil {
		log.Printf("автозагрузка: %v", err)
		return
	}
	d.cfg.Autostart = on
	d.applySettings()
}

// applyTheme переключает тему окна настроек и панели.
func (d *Dock) applyTheme() {
	if d.cfg.Theme == config.ThemeLight {
		kit.Use(kit.Light())
	} else {
		kit.Use(kit.Dark())
	}
	t := kit.T()
	if d.settings != nil {
		d.settings.SetColors(d.cfg.Theme != config.ThemeLight, t.Background, t.Foreground)
		d.settings.Update()
	}
	if d.overlay.win != nil {
		d.overlay.win.Update()
	}
	d.w.Update()
}

// applySettings нормализует изменённые настройки и применяет их к доку.
func (d *Dock) applySettings() {
	d.cfg.Normalize()
	d.updateZone()
	d.applyBoundsNow()
	if d.overlay.win != nil {
		ow, oh := d.overlaySize(d.metrics())
		if ow != d.overlay.w || oh != d.overlay.h {
			d.overlay.w, d.overlay.h = ow, oh
			d.moveOverlayOffscreen()
		}
	}
	if d.shown.Load() {
		d.ensureTicker()
	}
	d.w.Update()
}

// resetSettings возвращает параметры панели к значениям по умолчанию,
// сохраняя список элементов.
func (d *Dock) resetSettings() {
	def := config.Default()
	if d.cfg.Autostart {
		d.setAutostart(false)
	}
	d.cfg.IconSize = def.IconSize
	d.cfg.ZoomSize = def.ZoomSize
	d.cfg.ZoomWidth = def.ZoomWidth
	d.cfg.ZoomDurationMs = def.ZoomDurationMs
	d.cfg.Padding = def.Padding
	d.cfg.Spacing = def.Spacing
	d.cfg.HideDelayMs = def.HideDelayMs
	d.cfg.Theme = def.Theme
	d.applySettings()
	d.applyTheme()
	d.saveConfig()
}
