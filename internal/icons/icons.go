// Package icons извлекает значки приложений без WinAPI и внешних библиотек:
// из ресурсов PE-файлов (.exe/.dll), .ico и по ярлыкам .lnk.
package icons

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Extract возвращает значок приложения: для .exe/.dll — из ресурсов PE,
// для .ico — из файла, для .lnk — значок цели ярлыка (или его IconLocation).
func Extract(path string) (image.Image, error) {
	if strings.EqualFold(filepath.Ext(path), ".lnk") {
		target, iconLoc, err := lnkPaths(path)
		if err != nil {
			return nil, fmt.Errorf("ярлык %s: %w", filepath.Base(path), err)
		}
		if iconLoc != "" {
			if img, err := iconFromLocation(iconLoc); err == nil {
				return img, nil
			}
		}
		if target == "" {
			return nil, fmt.Errorf("ярлык %s: не указана цель", filepath.Base(path))
		}
		img, err := fileIcon(target, 0)
		if err != nil {
			return nil, fmt.Errorf("значок цели %s: %w", filepath.Base(target), err)
		}
		return img, nil
	}
	return fileIcon(path, 0)
}

// iconFromLocation разбирает IconLocation («файл,индекс») и читает указанный
// значок. Отрицательный индекс означает числовой идентификатор ресурса.
func iconFromLocation(loc string) (image.Image, error) {
	file, indexText := splitIconLocation(loc)
	if file == "" {
		return nil, errors.New("пустой путь значка")
	}
	index := 0
	if indexText != "" {
		n, err := strconv.Atoi(indexText)
		if err != nil {
			return nil, fmt.Errorf("индекс значка %q: %w", indexText, err)
		}
		index = n
	}
	return fileIcon(file, index)
}

// fileIcon читает значок из PE-файла (.exe/.dll) или .ico.
func fileIcon(path string, index int) (image.Image, error) {
	if strings.EqualFold(filepath.Ext(path), ".ico") {
		if index != 0 {
			return nil, fmt.Errorf("%s: индекс значка %d не поддерживается для .ico", filepath.Base(path), index)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return decodeICO(data)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := peIcon(f, index)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return img, nil
}
