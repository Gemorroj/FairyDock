package dock

// placement — результат раскладки: границы подложки и абсолютные Y верхов
// иконок в координатах рабочей области.
type placement struct {
	barTop float32
	barH   float32
	tops   []float32
}

// flowBlock — блок вертикального потока: иконка или промежуток. before —
// отступ перед блоком (промежуток между иконками).
type flowBlock struct {
	slot   int
	size   float32
	before float32
	gap    bool
}

// arrangeIcons — единая раскладка иконок и подложки для всех режимов.
// Иконки укладываются вплотную с промежутком spacing и центрируются в
// подложке; при увеличении стек может выступать за её края, как иконки
// выступают вправо.
//
// sizes — текущие размеры иконок, gap — высота промежутка перед позицией
// target (rank среди иконок без skip). При вставке файлов (skip < 0)
// промежуток временно увеличивает подложку; при перетаскивании (skip >= 0)
// остальные иконки занимают места вокруг промежутка, а при его схлопывании
// (gap → 0) плавно сдвигаются к центру.
func arrangeIcons(m metrics, restTop float32, sizes []float32, gap float32, target, skip int) placement {
	n := len(sizes)
	pl := placement{tops: make([]float32, n)}
	center := restTop + panelHeight(m)/2
	blocks := make([]flowBlock, 0, n+1)
	gapIdx := -1

	if skip >= 0 {
		// Перетаскивание: n блоков — оставшиеся иконки и промежуток на месте
		// цели. Промежуток заменяет одну иконку и её шаг.
		pl.barH = panelHeight(m)
		pl.barTop = center - pl.barH/2
		next := 0
		for pos := 0; pos < n; pos++ {
			if pos == target {
				gapIdx = len(blocks)
				blocks = append(blocks, flowBlock{slot: -1, size: gap, gap: true})
				continue
			}
			for next == skip {
				next++
			}
			if next < n {
				blocks = append(blocks, flowBlock{slot: next, size: sizes[next]})
				next++
			}
		}
		presence := min(max(gap/m.base, 0), 1)
		for k := 1; k < len(blocks); k++ {
			blocks[k].before = m.spacing
			if gapIdx >= 0 &&
				((gapIdx < len(blocks)-1 && k == gapIdx+1) ||
					(gapIdx == len(blocks)-1 && k == gapIdx)) {
				blocks[k].before *= presence
			}
		}
	} else {
		// Обычное наведение или вставка файлов: промежуток добавляет место
		// перед позицией target (target == n — в конец).
		pl.barH = panelHeight(m) + gap
		pl.barTop = center - pl.barH/2
		for j := 0; j < n; j++ {
			if j == target {
				before := float32(0)
				if j > 0 {
					before = m.spacing
				}
				blocks = append(blocks, flowBlock{slot: -1, size: gap, before: before, gap: true})
			}
			before := float32(0)
			if j > 0 && !blocks[len(blocks)-1].gap {
				before = m.spacing
			}
			blocks = append(blocks, flowBlock{slot: j, size: sizes[j], before: before})
		}
		if target == n {
			blocks = append(blocks, flowBlock{slot: -1, size: gap, gap: true})
		}
	}

	stackH := float32(0)
	for _, b := range blocks {
		stackH += b.before + b.size
	}
	pos := pl.barTop + (pl.barH-stackH)/2
	for _, b := range blocks {
		pos += b.before
		if !b.gap {
			pl.tops[b.slot] = pos
		}
		pos += b.size
	}
	return pl
}
