# FairyDock

Панель с иконками у левого края экрана Windows.
Go + [fairy](https://github.com/myparsleycat/fairy), без cgo.

## Сборка

Windows 10+ (amd64), Go 1.27+.

```powershell
go build -ldflags="-H=windowsgui" -o bin\fairydock.exe ./cmd/fairydock
go test ./...
go vet ./...
```

## Настройки

Настройки и лог: `%APPDATA%\FairyDock\` (`config.json` создаётся при первом запуске, лог — `fairydock.log`).

```json
{
  "iconSize": 64,
  "zoomSize": 120,
  "zoomWidth": 1.5,
  "zoomDurationMs": 50,
  "padding": 8,
  "spacing": 4,
  "hideDelayMs": 300,
  "theme": "dark",
  "autostart": false,
  "items": [
    { "path": "C:\\Apps\\Firefox.lnk", "title": "Firefox" },
    { "path": "C:\\Apps\\Max.lnk" }
  ]
}
```

Можно добавлять файлы, ярлыки и папки любых типов; `title` необязателен.
Основные параметры панели и тема (`dark` или `light`) меняются в окне «Настройки…» из контекстного меню.
