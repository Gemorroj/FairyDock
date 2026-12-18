# AGENTS.md

FairyDock — замена RocketDock (панель с иконками у левого края Windows). Go + fairy, без cgo.
Локальные правила — в `.ai/dev.md` (не коммитится). Текст и комментарии — по-русски, имена — по-английски.

## Команды

```powershell
go build -ldflags="-H=windowsgui" -o bin\fairydock.exe ./cmd/fairydock  # без флага exe откроет консоль
go test ./...
go vet ./...
gofmt -l .
windres -i cmd\fairydock\fairydock.rc -o cmd\fairydock\fairydock.syso -O coff -F pe-x86-64 -I cmd\fairydock  # пересобрать ресурс иконки exe
```

Иконка exe: `cmd/fairydock/fairydock.ico` (16–256 px), `fairydock.rc` и сгенерированный `fairydock.syso` (коммитится, Go линкует его автоматически).

Отладка: `FAIRYDOCK_DEBUG=1` (лог кадров в `fairydock.log`); сборка с `-tags fairydebug` включает `FAIRY_SCRIPT`/`FAIRY_SNAPSHOT`.
Документация fairy: `$(go env GOMODCACHE)\github.com\myparsleycat\fairy@v0.1.49\docs\README.md`.

## Неочевидное (не переоткрывать)

- **Стиль окна**: `WS_POPUP | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE`, topmost, без `WS_EX_APPWINDOW`. Если оставить `WS_CAPTION`/`WS_THICKFRAME`, DWM рисует у прозрачного окна рамку и кнопку закрытия — они видны сквозь прозрачные участки.
- **Размер окна из `frameTick` менять нельзя**: `WM_SIZE` ведёт к синхронному `renderFrame` и повторному входу в тик. Из тика — только `PostQuiet` (`syncBoundsFromTick`); из обработчиков событий — `applyBoundsNow`. Перемещение без смены размера безопасно.
- **Идентичность элементов fairy** = позиция в дереве + ключ. В `View` постоянный порядок детей корня (bar, placeholder, иконки, drop-line, label), скрытие через `.Hidden(true)`. Перетаскиваемая иконка остаётся в дереве на своём месте (`floating`), иначе fairy теряет элемент `p.drag` и не шлёт `DragMove`/`DragEnd`.
- **`OnFileDrop` нужен и на иконках**, а не только на панели: иконки перекрывают панель.
- **Контекстное меню**: перед `PopupMenu` окно временно делается foreground (иначе меню не закрывается кликом снаружи и уходит под док), на время `menuOpen` `frameTick` остановлен; после закрытия фокус возвращается прежнему окну, если пользователь не переключился.
- **Значки**: `internal/icons` без WinAPI и внешних библиотек — свой разбор PE-ресурсов (`pe.go`), ICO (`ico.go`: PNG и BMP с маской/палитрой) и ярлыков `.lnk` (`lnk.go`, узкие строки — Windows-1251). Берётся первая группа RT_GROUP_ICON из каталога ресурсов (там именованные по алфавиту — `MAINICON` у Delphi, затем числовые по ID); «самая крупная» или «первая по ID» даёт чужие иконки (TC, DownloadMaster). `SHGetFileInfo` пробовали — для `.lnk` отдаёт общую иконку/стрелку и мыло 32 px.
- **Координаты**: `layout().icons` в обычном режиме — локальные px окна; события fairy — тоже локальные px окна; при drag окно занимает всю рабочую область, и координаты совпадают с ней. Смещение захвата `offX/offY` — в координатах рабочей области (`appliedOrigin`).
- **Потоки и простой**: состояние дока меняется только на UI-потоке fairy. `watchCursor` (15 мс) показывает скрытый док и будит остановленный тик при сдвиге курсора; тик останавливается, когда всё успокоилось (`idle`). Когда док спрятан, рабочий набор выгружается (`win32.TrimWorkingSet`). `fairy.NewImage` — только на UI-потоке.
- **Конфиг** (`%APPDATA%\FairyDock\config.json`): `Save` атомарный, битый JSON не перезаписывается; поддерживаются только `.exe`/`.lnk`; изменения сохраняются после каждой операции.

## Коммиты

- Conventional Commits.
- Коммит — только после явного согласия автора; законченную задачу не дробить.
