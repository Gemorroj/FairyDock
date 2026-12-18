package icons

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"os"
	"unicode/utf16"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
)

// peIcon читает значок PE-файла (.exe/.dll) из секции ресурсов. Группы
// RT_GROUP_ICON идут в порядке каталога ресурсов: именованные по алфавиту
// (MAINICON у Delphi), затем числовые по возрастанию ID. index — индекс
// значка в этом порядке; отрицательный индекс задаёт числовой ID ресурса.
func peIcon(f *os.File, index int) (image.Image, error) {
	pf, err := pe.NewFile(f)
	if err != nil {
		return nil, err
	}
	defer pf.Close()

	sec, err := resourceSection(pf)
	if err != nil {
		return nil, err
	}
	root, err := parseResDir(sec, 0)
	if err != nil {
		return nil, err
	}
	groups, err := subdir(sec, root, rtGroupIcon)
	if err != nil {
		return nil, err
	}
	group, ok := pickGroup(groups, index)
	if !ok {
		return nil, fmt.Errorf("нет группы значков с индексом %d", index)
	}
	groupData, err := firstData(pf, sec, group)
	if err != nil {
		return nil, err
	}
	iconsDir, err := subdir(sec, root, rtIcon)
	if err != nil {
		return nil, err
	}
	icoData, err := buildICO(pf, sec, iconsDir, groupData)
	if err != nil {
		return nil, err
	}
	return decodeICO(icoData)
}

// pickGroup возвращает группу значков по индексу. При index = 0 это первая
// группа в порядке каталога (именованная, иначе с меньшим ID). Отрицательный
// index — числовой ID ресурса (как в imageres.dll,-101).
func pickGroup(groups resDir, index int) (resEntry, bool) {
	if index < 0 {
		id := uint64(-int64(index))
		if id > 0xFFFFFFFF {
			return resEntry{}, false
		}
		for _, e := range groups.ids {
			if uint64(e.id) == id {
				return e, true
			}
		}
		return resEntry{}, false
	}
	for _, e := range groups.named {
		if index == 0 {
			return e, true
		}
		index--
	}
	for _, e := range groups.ids {
		if index == 0 {
			return e, true
		}
		index--
	}
	return resEntry{}, false
}

// buildICO собирает ICO из группы GRPICONDIR и данных RT_ICON.
func buildICO(pf *pe.File, sec []byte, iconsDir resDir, groupData []byte) ([]byte, error) {
	if len(groupData) < 6 {
		return nil, errors.New("группа значков слишком короткая")
	}
	count := int(binary.LittleEndian.Uint16(groupData[4:]))
	if len(groupData) < 6+count*14 {
		return nil, errors.New("группа значков обрезана")
	}

	type icoEntry struct {
		width, height, colors, planesHi byte
		planes, bits                    uint16
		id                              uint16
	}
	var entries []icoEntry
	var blobs [][]byte
	for i := 0; i < count; i++ {
		p := 6 + i*14
		e := icoEntry{
			width:    groupData[p],
			height:   groupData[p+1],
			colors:   groupData[p+2],
			planesHi: groupData[p+3],
			planes:   binary.LittleEndian.Uint16(groupData[p+4:]),
			bits:     binary.LittleEndian.Uint16(groupData[p+6:]),
			id:       binary.LittleEndian.Uint16(groupData[p+12:]),
		}
		icon, ok := findID(iconsDir, uint32(e.id))
		if !ok {
			continue
		}
		data, err := firstData(pf, sec, icon)
		if err != nil {
			continue
		}
		entries = append(entries, e)
		blobs = append(blobs, data)
	}
	if len(entries) == 0 {
		return nil, errors.New("в группе нет доступных картинок")
	}

	var buf bytes.Buffer
	write := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) }
	write(uint16(0)) // reserved
	write(uint16(1)) // type: icon
	write(uint16(len(entries)))
	offset := uint32(6 + 16*len(entries))
	for i, e := range entries {
		write(e.width)
		write(e.height)
		write(e.colors)
		write(e.planesHi)
		write(e.planes)
		write(e.bits)
		write(uint32(len(blobs[i])))
		write(offset)
		offset += uint32(len(blobs[i]))
	}
	for _, b := range blobs {
		buf.Write(b)
	}
	return buf.Bytes(), nil
}

// findID ищет числовой ресурс с данным ID.
func findID(dir resDir, id uint32) (resEntry, bool) {
	for _, e := range dir.ids {
		if e.id == id {
			return e, true
		}
	}
	return resEntry{}, false
}

// subdir возвращает подкаталог ресурсов указанного типа (например, RT_ICON).
func subdir(sec []byte, root resDir, typ uint32) (resDir, error) {
	e, ok := findID(root, typ)
	if !ok || !e.isDir {
		return resDir{}, fmt.Errorf("нет ресурса типа %d", typ)
	}
	return parseResDir(sec, e.off)
}

// firstData читает данные ресурса из первого (по языку) подкаталога.
func firstData(pf *pe.File, sec []byte, e resEntry) ([]byte, error) {
	if !e.isDir {
		return resData(pf, sec, e.off)
	}
	langs, err := parseResDir(sec, e.off)
	if err != nil {
		return nil, err
	}
	var leaf resEntry
	switch {
	case len(langs.named) > 0:
		leaf = langs.named[0]
	case len(langs.ids) > 0:
		leaf = langs.ids[0]
	default:
		return nil, errors.New("пустой подкаталог ресурса")
	}
	if leaf.isDir {
		return nil, errors.New("неожиданный подкаталог в ресурсе")
	}
	return resData(pf, sec, leaf.off)
}

// resEntry — запись каталога ресурсов: именованная или с числовым ID.
type resEntry struct {
	name  string // для именованных
	id    uint32 // для числовых
	off   uint32 // смещение подкаталога или IMAGE_RESOURCE_DATA_ENTRY от начала секции
	isDir bool
}

// resDir — каталог ресурсов: именованные записи и записи с ID.
type resDir struct {
	named []resEntry
	ids   []resEntry
}

// parseResDir читает IMAGE_RESOURCE_DIRECTORY по смещению off от начала секции.
func parseResDir(sec []byte, off uint32) (resDir, error) {
	if int(off)+16 > len(sec) {
		return resDir{}, errors.New("каталог ресурсов обрезан")
	}
	nNamed := int(binary.LittleEndian.Uint16(sec[off+12:]))
	nIDs := int(binary.LittleEndian.Uint16(sec[off+14:]))
	var dir resDir
	for i := 0; i < nNamed+nIDs; i++ {
		p := int(off) + 16 + i*8
		if p+8 > len(sec) {
			return resDir{}, errors.New("каталог ресурсов обрезан")
		}
		nameField := binary.LittleEndian.Uint32(sec[p:])
		offField := binary.LittleEndian.Uint32(sec[p+4:])
		e := resEntry{isDir: offField&0x80000000 != 0, off: offField & 0x7FFFFFFF}
		if nameField&0x80000000 != 0 {
			name, err := resName(sec, nameField&0x7FFFFFFF)
			if err != nil {
				return resDir{}, err
			}
			e.name = name
			dir.named = append(dir.named, e)
		} else {
			e.id = nameField & 0x7FFFFFFF
			dir.ids = append(dir.ids, e)
		}
	}
	return dir, nil
}

// resName читает строку имени ресурса (UTF-16LE с длиной в начале).
func resName(sec []byte, off uint32) (string, error) {
	if int(off)+2 > len(sec) {
		return "", errors.New("имя ресурса обрезано")
	}
	n := int(binary.LittleEndian.Uint16(sec[off:]))
	p := int(off) + 2
	if p+n*2 > len(sec) {
		return "", errors.New("имя ресурса обрезано")
	}
	u := make([]uint16, n)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(sec[p+i*2:])
	}
	return string(utf16.Decode(u)), nil
}

// resData читает данные ресурса по смещению IMAGE_RESOURCE_DATA_ENTRY.
func resData(pf *pe.File, sec []byte, off uint32) ([]byte, error) {
	if int(off)+16 > len(sec) {
		return nil, errors.New("запись данных ресурса обрезана")
	}
	rva := binary.LittleEndian.Uint32(sec[off:])
	size := binary.LittleEndian.Uint32(sec[off+4:])
	return readRVA(pf, rva, size)
}

// resourceSection возвращает таблицу ресурсов PE-файла.
func resourceSection(pf *pe.File) ([]byte, error) {
	var rva, size uint32
	switch oh := pf.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		rva, size = oh.DataDirectory[2].VirtualAddress, oh.DataDirectory[2].Size
	case *pe.OptionalHeader64:
		rva, size = oh.DataDirectory[2].VirtualAddress, oh.DataDirectory[2].Size
	default:
		return nil, errors.New("неизвестный формат PE")
	}
	if rva == 0 || size == 0 {
		return nil, errors.New("нет таблицы ресурсов")
	}
	return readRVA(pf, rva, size)
}

// readRVA читает size байт по RVA образа из секций PE-файла.
func readRVA(pf *pe.File, rva, size uint32) ([]byte, error) {
	for _, s := range pf.Sections {
		if rva < s.VirtualAddress || rva >= s.VirtualAddress+s.Size {
			continue
		}
		data, err := s.Data()
		if err != nil {
			return nil, err
		}
		off := int(rva - s.VirtualAddress)
		if off+int(size) > len(data) {
			return nil, errors.New("данные ресурса выходят за секцию")
		}
		return data[off : off+int(size)], nil
	}
	return nil, fmt.Errorf("RVA 0x%X не найден в секциях", rva)
}
