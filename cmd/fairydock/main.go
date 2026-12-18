// Команда fairydock запускает док-панель FairyDock.
package main

import (
	"log"
	"os"

	"github.com/Gemorroj/FairyDock/internal/app"
	"github.com/Gemorroj/FairyDock/internal/win32"
)

func main() {
	if err := app.Run(); err != nil {
		// У GUI-программы может не быть консоли — показываем ошибку окном.
		log.Println(err)
		win32.ErrorBox("FairyDock", err.Error())
		os.Exit(1)
	}
}
