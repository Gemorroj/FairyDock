package dock

import (
	"fmt"
	"image"
	"io"
	"log/slog"
	"testing"
)

func TestIconStoreQueueDoesNotDropRequests(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := newIconStore(func(string) (image.Image, error) { return nil, nil }, logger)
	for i := range 300 {
		s.request(fmt.Sprintf(`C:\app%d.exe`, i))
	}
	// Повторный запрос того же пути не должен добавлять дубликат.
	s.request(`C:\app0.exe`)
	if len(s.pending) != 300 {
		t.Errorf("в очереди %d путей, хотели 300", len(s.pending))
	}
	seen := make(map[string]bool)
	for {
		path, ok := s.next()
		if !ok {
			break
		}
		if seen[path] {
			t.Errorf("путь %q получен из очереди дважды", path)
		}
		seen[path] = true
	}
	if len(seen) != 300 {
		t.Errorf("из очереди получено %d путей, хотели 300", len(seen))
	}
}
