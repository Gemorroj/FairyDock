package app

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupLogRestoresLogger(t *testing.T) {
	prevWriter := log.Writer()
	prevFlags := log.Flags()
	dir := t.TempDir()
	closeLog := setupLog(dir)
	log.Printf("тестовая запись")
	closeLog()

	if log.Writer() != prevWriter || log.Flags() != prevFlags {
		t.Error("setupLog не восстановил настройки глобального логгера")
	}
	data, err := os.ReadFile(filepath.Join(dir, "fairydock.log"))
	if err != nil {
		t.Fatalf("чтение лога: %v", err)
	}
	if !strings.Contains(string(data), "тестовая запись") {
		t.Errorf("в логе нет записи: %q", data)
	}
}
