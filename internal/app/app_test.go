package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupLogWritesToFile(t *testing.T) {
	dir := t.TempDir()
	logger, closeLog := setupLog(dir)
	logger.Info("тестовая запись", "key", "value")
	logger.Debug("отладочная запись")
	closeLog()

	data, err := os.ReadFile(filepath.Join(dir, "fairydock.log"))
	if err != nil {
		t.Fatalf("чтение лога: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "тестовая запись") {
		t.Errorf("в логе нет записи: %q", text)
	}
	if strings.Contains(text, "отладочная запись") {
		t.Errorf("отладочная запись попала в лог без FAIRYDOCK_DEBUG: %q", text)
	}
}

func TestSetupLogDebugLevel(t *testing.T) {
	t.Setenv("FAIRYDOCK_DEBUG", "1")
	dir := t.TempDir()
	logger, closeLog := setupLog(dir)
	logger.Debug("отладочная запись")
	closeLog()

	data, err := os.ReadFile(filepath.Join(dir, "fairydock.log"))
	if err != nil {
		t.Fatalf("чтение лога: %v", err)
	}
	if !strings.Contains(string(data), "отладочная запись") {
		t.Errorf("в логе нет отладочной записи: %q", data)
	}
}
