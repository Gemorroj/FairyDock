package dock

import (
	"image"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/myparsleycat/fairy"
)

// iconStore хранит кэш значков и загружает недостающие в фоне. Кэш, pending и
// применение результата к элементам работают на UI-потоке; очередь запросов
// защищена мьютексом, потому что её читает воркер.
type iconStore struct {
	extract func(string) (image.Image, error)
	log     *slog.Logger

	icons   map[string]*fairy.Image // кэш иконок по пути в нижнем регистре
	pending map[string]bool         // иконки, которые ещё загружаются

	mu    sync.Mutex
	queue []string
	wake  chan struct{}
}

func newIconStore(extract func(string) (image.Image, error), logger *slog.Logger) *iconStore {
	return &iconStore{
		extract: extract,
		log:     logger,
		icons:   make(map[string]*fairy.Image),
		pending: make(map[string]bool),
		wake:    make(chan struct{}, 1),
	}
}

// start запускает фоновый воркер; deliver вызывается на UI-потоке.
func (s *iconStore) start(deliver func(path string, img image.Image)) {
	go s.worker(deliver)
}

func (s *iconStore) worker(deliver func(path string, img image.Image)) {
	for {
		path, ok := s.next()
		if !ok {
			<-s.wake
			continue
		}
		img, err := s.extract(path)
		if err != nil {
			s.log.Error("значок", "path", path, "err", err)
			img = nil
		}
		p, result := path, img
		fairy.Go(func() {
			delete(s.pending, iconKey(p))
			deliver(p, result)
		})
	}
}

// request ставит путь в очередь на извлечение значка, если его ещё нет в
// кэше и он не загружается. Вызывать на UI-потоке.
func (s *iconStore) request(path string) {
	key := iconKey(path)
	if _, ok := s.icons[key]; ok {
		return
	}
	if s.pending[key] {
		return
	}
	s.pending[key] = true
	s.mu.Lock()
	s.queue = append(s.queue, path)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// next забирает следующий путь из очереди воркера.
func (s *iconStore) next() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return "", false
	}
	path := s.queue[0]
	copy(s.queue, s.queue[1:])
	s.queue = s.queue[:len(s.queue)-1]
	return path, true
}

// get возвращает закэшированный значок или nil. Вызывать на UI-потоке.
func (s *iconStore) get(path string) *fairy.Image {
	return s.icons[iconKey(path)]
}

func (s *iconStore) has(key string) bool {
	_, ok := s.icons[key]
	return ok
}

func (s *iconStore) put(key string, img *fairy.Image) {
	s.icons[key] = img
}

// evict удаляет значок из кэша, если used(key) сообщает, что он больше не
// нужен ни одному элементу дока.
func (s *iconStore) evict(key string, used func(string) bool) {
	if _, ok := s.icons[key]; !ok || used(key) {
		return
	}
	delete(s.icons, key)
}

// idle сообщает, что все значки загружены и в кэше есть хотя бы один значок.
func (s *iconStore) idle() bool {
	return len(s.pending) == 0 && len(s.icons) > 0
}

// iconKey нормализует путь для использования как ключ кэша иконок.
func iconKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}
