package icons

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractExe(t *testing.T) {
	exePath := filepath.Join(os.Getenv("WINDIR"), "explorer.exe")
	if _, err := os.Stat(exePath); err != nil {
		t.Skipf("нет %s: %v", exePath, err)
	}
	img, err := Extract(exePath)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		t.Errorf("неожиданный размер значка %dx%d", b.Dx(), b.Dy())
	}
}

func TestExtractArbitraryFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "заметка.txt")
	if err := os.WriteFile(path, []byte("привет"), 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := Extract(path)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		t.Errorf("неожиданный размер значка %dx%d", b.Dx(), b.Dy())
	}
}

func TestExtractFolder(t *testing.T) {
	img, err := Extract(t.TempDir())
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		t.Errorf("неожиданный размер значка %dx%d", b.Dx(), b.Dy())
	}
}

func TestExtractMissing(t *testing.T) {
	if _, err := Extract(filepath.Join(t.TempDir(), "нет-такого.exe")); err == nil {
		t.Error("Extract вернул nil для несуществующего файла")
	}
}
