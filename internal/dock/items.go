package dock

import (
	"slices"

	"github.com/Gemorroj/FairyDock/internal/config"
)

// itemList — список элементов дока и его синхронизация с настройками.
// Единственное место, где меняются слоты и cfg.Items вместе.
type itemList struct {
	cfg   *config.Config
	icons *iconStore
	slots []*slot
}

func newItemList(cfg *config.Config, icons *iconStore) *itemList {
	l := &itemList{cfg: cfg, icons: icons}
	for _, it := range cfg.Items {
		l.slots = append(l.slots, newSlot(it, cfg.IconSize))
	}
	return l
}

// add добавляет элемент в настройки и на док на позицию at. Позиция
// прижимается к границам списка. Возвращает фактическую позицию вставки и
// false, если путь пустой или уже есть на доке.
func (l *itemList) add(path string, at int) (int, bool) {
	if at < 0 {
		at = 0
	}
	if at > len(l.slots) {
		at = len(l.slots)
	}
	it, ok := l.cfg.Add(path, at)
	if !ok {
		return 0, false
	}
	s := newSlot(it, l.cfg.IconSize)
	s.icon = l.icons.get(it.Path)
	l.slots = slices.Insert(l.slots, at, s)
	l.icons.request(it.Path)
	return at, true
}

// remove удаляет элемент с позиции i из настроек и списка и вычищает
// неиспользуемый значок из кэша.
func (l *itemList) remove(i int) bool {
	if i < 0 || i >= len(l.slots) {
		return false
	}
	key := iconKey(l.slots[i].item.Path)
	l.cfg.RemoveAt(i)
	l.slots = slices.Delete(l.slots, i, i+1)
	l.icons.evict(key, l.usesIcon)
	return true
}

// move переносит элемент с позиции from на позицию to в итоговом списке.
// Возвращает новый индекс элемента.
func (l *itemList) move(from, to int) int {
	if from < 0 || from >= len(l.slots) {
		return from
	}
	newIdx := l.cfg.Move(from, to)
	if newIdx == from {
		return from
	}
	s := l.slots[from]
	l.slots = slices.Delete(l.slots, from, from+1)
	l.slots = slices.Insert(l.slots, newIdx, s)
	return newIdx
}

// usesIcon сообщает, ссылается ли на значок с ключом key хотя бы один слот.
func (l *itemList) usesIcon(key string) bool {
	for _, s := range l.slots {
		if iconKey(s.item.Path) == key {
			return true
		}
	}
	return false
}
