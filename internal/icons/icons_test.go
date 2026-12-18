package icons

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPickGroup(t *testing.T) {
	groups := resDir{
		named: []resEntry{{name: "MAINICON", off: 2}},
		ids:   []resEntry{{id: 1, off: 3}, {id: 48, off: 6}, {id: 201, off: 4}},
	}
	// index 0 — первая группа каталога: именованная важнее числовых.
	for _, c := range []struct {
		index int
		want  resEntry
	}{
		{0, resEntry{name: "MAINICON", off: 2}},
		{1, resEntry{id: 1, off: 3}},
		{2, resEntry{id: 48, off: 6}},
		{3, resEntry{id: 201, off: 4}},
		{-1, resEntry{id: 1, off: 3}},   // отрицательный индекс — ID ресурса
		{-48, resEntry{id: 48, off: 6}}, // отрицательный индекс — ID ресурса
	} {
		e, ok := pickGroup(groups, c.index)
		if !ok || e != c.want {
			t.Errorf("pickGroup(%d) = %+v, %v; хотели %+v", c.index, e, ok, c.want)
		}
	}
	for _, index := range []int{4, -2, -999} {
		if _, ok := pickGroup(groups, index); ok {
			t.Errorf("pickGroup(%d) нашёл несуществующую группу", index)
		}
	}
	// Без именованных порядок числовых сохраняется (по возрастанию ID).
	e, ok := pickGroup(resDir{ids: []resEntry{{id: 48, off: 6}, {id: 201, off: 4}}}, 1)
	if !ok || e.id != 201 {
		t.Errorf("выбрана группа %+v, хотели id=201", e)
	}
	if _, ok := pickGroup(resDir{}, 0); ok {
		t.Error("в пустом каталоге не должно быть группы")
	}
}

func TestIconFromLocationErrors(t *testing.T) {
	if _, err := iconFromLocation(""); err == nil {
		t.Error("пустой IconLocation должен быть ошибкой")
	}
	if _, err := iconFromLocation(`C:\x.exe,abc`); err == nil {
		t.Error("нечисловой индекс должен быть ошибкой")
	}
	if _, err := iconFromLocation(`C:\x.ico,2`); err == nil {
		t.Error("ненулевой индекс для .ico должен быть ошибкой")
	}
}

func TestLnkPathsIconLocation(t *testing.T) {
	t.Setenv("ICONS_TEST_DIR", `C:\Windows\System32`)
	data := make([]byte, 0x4C)
	binary.LittleEndian.PutUint32(data[0:], 0x4C)
	copy(data[4:20], shellLinkCLSID)
	binary.LittleEndian.PutUint32(data[20:], hasIconLocation)
	loc := `%ICONS_TEST_DIR%\shell32.dll,3`
	var buf bytes.Buffer
	buf.Write(data)
	if err := binary.Write(&buf, binary.LittleEndian, uint16(len(loc))); err != nil {
		t.Fatal(err)
	}
	buf.WriteString(loc)
	path := filepath.Join(t.TempDir(), "test.lnk")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	target, iconLoc, err := lnkPaths(path)
	if err != nil {
		t.Fatalf("lnkPaths: %v", err)
	}
	if target != "" {
		t.Errorf("target = %q, хотели пустой", target)
	}
	if want := `C:\Windows\System32\shell32.dll,3`; iconLoc != want {
		t.Errorf("iconLocation = %q, хотели %q", iconLoc, want)
	}
}

func makeICO(width, height, bits int, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, uint16(0))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	b.WriteByte(byte(width))
	b.WriteByte(byte(height))
	b.WriteByte(0)
	b.WriteByte(0)
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint16(bits))
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(payload)))
	_ = binary.Write(&b, binary.LittleEndian, uint32(6+16))
	b.Write(payload)
	return b.Bytes()
}

func TestDecodeICOPNG(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	want := color.NRGBA{R: 10, G: 20, B: 30, A: 200}
	src.SetNRGBA(0, 0, want)
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, src); err != nil {
		t.Fatal(err)
	}
	img, err := decodeICO(makeICO(2, 2, 32, pngData.Bytes()))
	if err != nil {
		t.Fatalf("decodeICO: %v", err)
	}
	if got := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA); got != want {
		t.Errorf("пиксель = %+v, хотели %+v", got, want)
	}
}

func TestDecodeICOBMP32(t *testing.T) {
	const w, h = 2, 2
	rowSize := ((w*32 + 31) / 32) * 4
	maskRow := ((w + 31) / 32) * 4
	dib := make([]byte, 40+rowSize*h+maskRow*h)
	binary.LittleEndian.PutUint32(dib[0:], 40)
	binary.LittleEndian.PutUint32(dib[4:], w)
	binary.LittleEndian.PutUint32(dib[8:], h*2)
	binary.LittleEndian.PutUint16(dib[12:], 1)
	binary.LittleEndian.PutUint16(dib[14:], 32)
	// Нижняя строка (y=1): красный с альфой и прозрачный зелёный.
	copy(dib[40:], []byte{0, 0, 255, 128, 0, 255, 0, 0})
	// Верхняя строка (y=0): синий непрозрачный и прозрачный.
	copy(dib[40+rowSize:], []byte{255, 0, 0, 255, 0, 0, 0, 0})
	img, err := decodeICO(makeICO(w, h, 32, dib))
	if err != nil {
		t.Fatalf("decodeICO: %v", err)
	}
	cases := []struct {
		x, y int
		want color.NRGBA
	}{
		{0, 0, color.NRGBA{R: 0, G: 0, B: 255, A: 255}}, // синий
		{0, 1, color.NRGBA{R: 255, G: 0, B: 0, A: 128}}, // полупрозрачный красный
		{1, 1, color.NRGBA{R: 0, G: 255, B: 0, A: 0}},   // прозрачный
	}
	for _, c := range cases {
		if got := color.NRGBAModel.Convert(img.At(c.x, c.y)).(color.NRGBA); got != c.want {
			t.Errorf("пиксель (%d,%d) = %+v, хотели %+v", c.x, c.y, got, c.want)
		}
	}
}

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
	if b.Dx() == 0 || b.Dx() != b.Dy() {
		t.Errorf("неожиданный размер значка %dx%d", b.Dx(), b.Dy())
	}
}

func TestExtractMissing(t *testing.T) {
	if _, err := Extract(filepath.Join(t.TempDir(), "нет-такого.exe")); err == nil {
		t.Error("Extract вернул nil для несуществующего файла")
	}
}

func TestExpandEnv(t *testing.T) {
	t.Setenv("ICONS_TEST_DIR", `C:\Windows`)
	cases := map[string]string{
		`%ICONS_TEST_DIR%\system32\shell32.dll`: `C:\Windows\system32\shell32.dll`,
		`без переменных`:                        `без переменных`,
		`%НЕТ_ТАКОЙ_ПЕРЕМЕННОЙ%\a.ico`:          `%НЕТ_ТАКОЙ_ПЕРЕМЕННОЙ%\a.ico`,
		`100%`: `100%`,
	}
	for in, want := range cases {
		if got := expandEnv(in); got != want {
			t.Errorf("expandEnv(%q) = %q, хотели %q", in, got, want)
		}
	}
}

func TestDecodeCP1251(t *testing.T) {
	// «Яндекс» в Windows-1251: DF ED E4 E5 EA F1.
	in := []byte{0xDF, 0xED, 0xE4, 0xE5, 0xEA, 0xF1}
	if got := decodeCP1251(in); got != "Яндекс" {
		t.Errorf("decodeCP1251 = %q, хотели «Яндекс»", got)
	}
	if got := cstrCP1251([]byte{'A', 'B', 0, 'C'}); got != "AB" {
		t.Errorf("cstrCP1251 = %q, хотели «AB»", got)
	}
	if got := cstrUTF16([]byte{'A', 0, 0, 0, 'B', 0}); got != "A" {
		t.Errorf("cstrUTF16 = %q, хотели «A»", got)
	}
}

func TestSplitIconLocation(t *testing.T) {
	if p, idx := splitIconLocation(`C:\Windows\shell32.dll,0`); p != `C:\Windows\shell32.dll` || idx != "0" {
		t.Errorf("splitIconLocation = %q, %q", p, idx)
	}
	if p, idx := splitIconLocation(`C:\a\b.ico`); p != `C:\a\b.ico` || idx != "" {
		t.Errorf("splitIconLocation без индекса = %q, %q", p, idx)
	}
}
