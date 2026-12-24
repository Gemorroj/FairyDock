// Команда fairydock запускает док-панель FairyDock.
package main

import (
	"log/slog"
	"os"

	"github.com/Gemorroj/FairyDock/internal/app"
	"github.com/Gemorroj/FairyDock/internal/win32"
)

func main() {
	if err := app.Run(); err != nil {
		console := slog.New(slog.NewTextHandler(os.Stderr, nil))
		console.Error("ошибка запуска", "err", err)
		// У GUI-программы может не быть консоли — показываем ошибку окном.
		win32.ErrorBox("FairyDock", err.Error())
		os.Exit(1)
	}
}
