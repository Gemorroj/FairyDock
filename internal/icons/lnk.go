package icons

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Флаги заголовка ярлыка (MS-SHLLINK).
const (
	hasLinkTargetIDList = 0x0001
	hasLinkInfo         = 0x0002
	hasName             = 0x0004
	hasRelativePath     = 0x0008
	hasWorkingDir       = 0x0010
	hasArguments        = 0x0020
	hasIconLocation     = 0x0040
	isUnicode           = 0x0080
)

// shellLinkCLSID — CLSID ярлыка 00021401-0000-0000-C000-000000000046.
var shellLinkCLSID = []byte{
	0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00,
	0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46,
}

// lnkPaths читает ярлык (.lnk) и возвращает путь к его цели и строку
// IconLocation. Разбираются только нужные части формата: LinkInfo и
// строковые данные; список объектов (LinkTargetIDList) пропускается.
func lnkPaths(path string) (target, iconLocation string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	if len(data) < 0x4C || binary.LittleEndian.Uint32(data[0:]) != 0x4C || !bytes.Equal(data[4:20], shellLinkCLSID) {
		return "", "", errors.New("не файл ярлыка")
	}
	flags := binary.LittleEndian.Uint32(data[20:])
	pos := 0x4C

	if flags&hasLinkTargetIDList != 0 {
		if pos+2 > len(data) {
			return "", "", errors.New("ярлык обрезан")
		}
		pos += 2 + int(binary.LittleEndian.Uint16(data[pos:]))
	}
	if flags&hasLinkInfo != 0 {
		if pos+4 > len(data) {
			return "", "", errors.New("ярлык обрезан")
		}
		size := int(binary.LittleEndian.Uint32(data[pos:]))
		if size < 0x1C || pos+size > len(data) {
			return "", "", errors.New("неверный размер LinkInfo")
		}
		target = parseLinkInfo(data[pos : pos+size])
		pos += size
	}

	// Строковые данные идут строго в этом порядке.
	readString := func() (string, bool) {
		if pos+2 > len(data) {
			return "", false
		}
		n := int(binary.LittleEndian.Uint16(data[pos:]))
		pos += 2
		if flags&isUnicode != 0 {
			if pos+n*2 > len(data) {
				return "", false
			}
			u := make([]uint16, n)
			for i := range u {
				u[i] = binary.LittleEndian.Uint16(data[pos+i*2:])
			}
			pos += n * 2
			return string(utf16.Decode(u)), true
		}
		if pos+n > len(data) {
			return "", false
		}
		s := decodeCP1251(data[pos : pos+n])
		pos += n
		return s, true
	}
	if flags&hasName != 0 {
		_, _ = readString()
	}
	var rel string
	if flags&hasRelativePath != 0 {
		rel, _ = readString()
	}
	if flags&hasWorkingDir != 0 {
		_, _ = readString()
	}
	if flags&hasArguments != 0 {
		_, _ = readString()
	}
	if flags&hasIconLocation != 0 {
		if loc, ok := readString(); ok && loc != "" {
			iconLocation = expandEnv(loc)
		}
	}
	if target == "" && rel != "" {
		target = filepath.Clean(filepath.Join(filepath.Dir(path), rel))
	}
	return target, iconLocation, nil
}

// parseLinkInfo достаёт путь к локальной цели из секции LinkInfo.
func parseLinkInfo(li []byte) string {
	headerSize := int(binary.LittleEndian.Uint32(li[4:]))
	liFlags := binary.LittleEndian.Uint32(li[8:])
	localBase := int(binary.LittleEndian.Uint32(li[16:]))
	commonSuffix := int(binary.LittleEndian.Uint32(li[24:]))
	localBaseUni, commonSuffixUni := 0, 0
	if headerSize >= 0x24 && len(li) >= 0x24 {
		localBaseUni = int(binary.LittleEndian.Uint32(li[28:]))
		commonSuffixUni = int(binary.LittleEndian.Uint32(li[32:]))
	}
	var target string
	if liFlags&1 != 0 { // VolumeIDAndLocalBasePath
		target = linkInfoString(li, localBaseUni, localBase)
	}
	suffix := ""
	if commonSuffixUni != 0 || commonSuffix != 0 {
		suffix = linkInfoString(li, commonSuffixUni, commonSuffix)
	}
	return target + suffix
}

// linkInfoString читает строку из LinkInfo: Unicode-вариант, если он есть,
// иначе узкий (Windows-1251).
func linkInfoString(li []byte, uniOff, ansiOff int) string {
	if uniOff > 0 && uniOff < len(li) {
		return cstrUTF16(li[uniOff:])
	}
	if ansiOff > 0 && ansiOff < len(li) {
		return cstrCP1251(li[ansiOff:])
	}
	return ""
}

// cstrUTF16 читает строку UTF-16LE до нулевого символа.
func cstrUTF16(b []byte) string {
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		v := binary.LittleEndian.Uint16(b[i:])
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

// cstrCP1251 читает строку в Windows-1251 до нулевого байта.
func cstrCP1251(b []byte) string {
	end := bytes.IndexByte(b, 0)
	if end >= 0 {
		b = b[:end]
	}
	return decodeCP1251(b)
}

// cp1251High — символы Windows-1251 для байтов 0x80..0xBF; байты 0xC0..0xFF —
// буквы А..я подряд (0x410..0x44F).
var cp1251High = [64]rune{
	0x0402, 0x0403, 0x201A, 0x0453, 0x201E, 0x2026, 0x2020, 0x2021,
	0x20AC, 0x2030, 0x0409, 0x2039, 0x040A, 0x040C, 0x040B, 0x040F,
	0x0452, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x0098, 0x2122, 0x0459, 0x203A, 0x045A, 0x045C, 0x045B, 0x045F,
	0x00A0, 0x040E, 0x045E, 0x0408, 0x00A4, 0x0490, 0x00A6, 0x00A7,
	0x0401, 0x00A9, 0x0404, 0x00AB, 0x00AC, 0x00AD, 0x00AE, 0x0407,
	0x00B0, 0x00B1, 0x0406, 0x0456, 0x0491, 0x00B5, 0x00B6, 0x00B7,
	0x0451, 0x2116, 0x0454, 0x00BB, 0x0458, 0x0405, 0x0455, 0x0457,
}

// decodeCP1251 переводит байты Windows-1251 в UTF-8.
func decodeCP1251(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		switch {
		case c < 0x80:
			r[i] = rune(c)
		case c < 0xC0:
			r[i] = cp1251High[c-0x80]
		default:
			r[i] = rune(0x0410 + int(c-0xC0))
		}
	}
	return string(r)
}

// splitIconLocation отделяет путь значка от индекса: «shell32.dll,0» → «shell32.dll».
func splitIconLocation(loc string) (path, index string) {
	if i := strings.LastIndex(loc, ","); i >= 0 {
		return strings.TrimSpace(loc[:i]), strings.TrimSpace(loc[i+1:])
	}
	return strings.TrimSpace(loc), ""
}

// expandEnv раскрывает переменные окружения в формате %NAME% (как в IconLocation).
func expandEnv(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '%')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		j := strings.IndexByte(s[i+1:], '%')
		if j < 0 {
			b.WriteString(s)
			return b.String()
		}
		name := s[i+1 : i+1+j]
		b.WriteString(s[:i])
		if v, ok := os.LookupEnv(name); ok && name != "" {
			b.WriteString(v)
		} else {
			b.WriteString(s[i : i+j+2])
		}
		s = s[i+j+2:]
	}
}
