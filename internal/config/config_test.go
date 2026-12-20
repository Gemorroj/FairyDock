package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDisplayTitle(t *testing.T) {
	cases := []struct {
		item Item
		want string
	}{
		{Item{Path: `C:\Program Files\Telegram\Telegram.exe`}, "Telegram"},
		{Item{Path: `C:\Apps\Firefox.lnk`}, "Firefox"},
		{Item{Path: `C:\Apps\Firefox.lnk`, Title: "  Мой Firefox  "}, "Мой Firefox"},
		{Item{Path: `C:\Apps\TOTALCMD64.EXE`}, "TOTALCMD64"},
	}
	for _, c := range cases {
		if got := c.item.DisplayTitle(); got != c.want {
			t.Errorf("DisplayTitle(%+v) = %q, хотели %q", c.item, got, c.want)
		}
	}
}

func TestDefaultIsValid(t *testing.T) {
	c := Default()
	c.Normalize()
	if c.Version != Version {
		t.Errorf("Version = %d, хотели %d", c.Version, Version)
	}
	if c.IconSize != 64 || c.ZoomSize != 120 || c.ZoomWidth != 1.5 || c.ZoomDurationMs != 50 || c.Padding != 8 || c.Spacing != 4 || c.Theme != ThemeDark || c.Autostart {
		t.Errorf("неожиданные значения по умолчанию: %+v", c)
	}
	if c.Items == nil || len(c.Items) != 0 {
		t.Errorf("Items = %#v, хотели пустой не nil срез", c.Items)
	}
}

func TestLoadCreatesDefaultFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", FileName)
	c, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Items) != 0 || c.IconSize != 64 {
		t.Errorf("получены не настройки по умолчанию: %+v", c)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("файл настроек не создан: %v", err)
	}
}

func TestLoadKeepsDefaultsForMissingFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	// Есть только один элемент и размер иконки; остальные поля должны взяться по умолчанию.
	data := `{"iconSize": 64, "items": [{"path": "C:\\Apps\\Test.exe"}]}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.IconSize != 64 {
		t.Errorf("IconSize = %v, хотели 64", c.IconSize)
	}
	if c.ZoomSize != 120 || c.ZoomWidth != 1.5 || c.ZoomDurationMs != 50 || c.Padding != 8 || c.Spacing != 4 || c.HideDelayMs != 300 || c.Version != Version {
		t.Errorf("поля по умолчанию не применились: %+v", c)
	}
	if len(c.Items) != 1 || c.Items[0].Path != `C:\Apps\Test.exe` {
		t.Errorf("Items = %+v", c.Items)
	}
}

func TestLoadNormalizesAndDeduplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	data := `{
		"iconSize": 1, "zoomSize": 5, "zoomWidth": 99, "zoomDurationMs": 1,
		"padding": 100, "spacing": 100, "hideDelayMs": -5, "theme": "neon",
		"items": [
			{"path": "C:\\Apps\\A.exe"},
			{"path": "c:\\apps\\a.EXE"},
			{"path": "C:\\Folder"},
			{"path": "C:\\notes.txt"},
			{"path": " C:\\Apps\\B.lnk ", "title": " Бэ "}
		]
	}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.IconSize != 16 || c.ZoomSize != 16 || c.ZoomWidth != 3 || c.ZoomDurationMs != 30 || c.Padding != 32 || c.Spacing != 32 || c.HideDelayMs != 0 || c.Theme != ThemeDark {
		t.Errorf("значения не приведены к допустимым: %+v", c)
	}
	if len(c.Items) != 4 {
		t.Fatalf("Items = %+v, хотели 4 элемента", c.Items)
	}
	if c.Items[0].Path != `C:\Apps\A.exe` || c.Items[1].Path != `C:\Folder` ||
		c.Items[2].Path != `C:\notes.txt` || c.Items[3].Path != `C:\Apps\B.lnk` || c.Items[3].Title != "Бэ" {
		t.Errorf("Items = %+v", c.Items)
	}
}

func TestLoadRejectsNewerVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	data := `{"version": 99, "items": []}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load принял файл будущей версии формата")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != data {
		t.Errorf("файл будущей версии был изменён: %q", got)
	}
}

func TestSaveNormalizes(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	c := Default()
	c.Version = 99
	c.IconSize = 1
	c.Items = []Item{{Path: `C:\A.exe`}, {Path: `c:\a.EXE`}}
	if err := Save(path, c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Version != Version || got.IconSize != 16 || len(got.Items) != 1 {
		t.Errorf("сохранённые настройки не нормализованы: %+v", got)
	}
}

func TestLoadBrokenJSONDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	broken := `{"items": [`
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load вернул nil для битого JSON")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != broken {
		t.Errorf("битый файл был перезаписан: %q", data)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deep", "dir", FileName)
	c := Default()
	c.IconSize = 40
	c.ZoomSize = 96
	c.HideDelayMs = 0
	c.Theme = ThemeLight
	c.Autostart = true
	c.Items = []Item{{Path: `C:\Apps\A.exe`, Title: "Первый"}, {Path: `C:\Apps\B.lnk`}}
	if err := Save(path, c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.IconSize != 40 || got.ZoomSize != 96 || got.HideDelayMs != 0 || got.Theme != ThemeLight || !got.Autostart {
		t.Errorf("настройки не совпали: %+v", got)
	}
	if len(got.Items) != 2 || got.Items[0] != c.Items[0] || got.Items[1] != c.Items[1] {
		t.Errorf("Items = %+v, хотели %+v", got.Items, c.Items)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\"title\": \"Первый\"") {
		t.Errorf("в JSON нет заголовка с кириллицей: %s", raw)
	}
}

func TestItemOperations(t *testing.T) {
	c := Default()
	if _, ok := c.Add(`C:\A.exe`, 0); !ok {
		t.Fatal("Add A.exe не сработал")
	}
	if _, ok := c.Add(`C:\A.EXE`, 0); ok {
		t.Fatal("Add принял дубликат без учёта регистра")
	}
	if _, ok := c.Add(`   `, 0); ok {
		t.Fatal("Add принял пустой путь")
	}
	if _, ok := c.Add(`C:\folder`, 0); !ok {
		t.Fatal("Add не принял папку")
	}
	if !c.RemoveAt(0) {
		t.Fatal("RemoveAt(0) = false")
	}
	c.Add(`C:\B.lnk`, 1)
	c.Add(`C:\C.exe`, 99) // позиция прижимается к концу
	c.Add(`C:\D.exe`, -5) // позиция прижимается к началу

	paths := func() []string {
		var out []string
		for _, it := range c.Items {
			out = append(out, filepath.Base(it.Path))
		}
		return out
	}

	if got := strings.Join(paths(), ","); got != "D.exe,A.exe,B.lnk,C.exe" {
		t.Fatalf("после вставок: %s", got)
	}
	if c.IndexOf(`c:\b.LNK`) != 2 {
		t.Errorf("IndexOf(B.lnk) = %d, хотели 2", c.IndexOf(`c:\b.LNK`))
	}

	// Move: перенос на позицию в итоговом списке.
	if got := c.Move(0, 2); got != 2 {
		t.Errorf("Move(0,2) вернул %d, хотели 2", got)
	}
	if got := strings.Join(paths(), ","); got != "A.exe,B.lnk,D.exe,C.exe" {
		t.Errorf("после Move(0,2): %s", got)
	}
	if got := c.Move(3, 0); got != 0 {
		t.Errorf("Move(3,0) вернул %d, хотели 0", got)
	}
	if got := strings.Join(paths(), ","); got != "C.exe,A.exe,B.lnk,D.exe" {
		t.Errorf("после Move(3,0): %s", got)
	}
	c.Move(1, 1) // без изменений
	if got := strings.Join(paths(), ","); got != "C.exe,A.exe,B.lnk,D.exe" {
		t.Errorf("Move без изменений что-то сломал: %s", got)
	}

	if !c.RemoveAt(1) {
		t.Fatal("RemoveAt(1) = false")
	}
	if c.RemoveAt(99) || c.RemoveAt(-1) {
		t.Error("RemoveAt принял некорректный индекс")
	}
	if got := strings.Join(paths(), ","); got != "C.exe,B.lnk,D.exe" {
		t.Errorf("после RemoveAt(1): %s", got)
	}
}
