// Package icons извлекает значки файлов через оболочку Windows.
package icons

import (
	"image"
	"os"
)

// Extract возвращает крупный значок файла или папки, который показывает
// проводник Windows (через IShellItemImageFactory).
func Extract(path string) (image.Image, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	return shellIcon(path)
}
