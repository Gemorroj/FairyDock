package dock

// baseContentHeight — высота стека иконок в покое без отступов.
func baseContentHeight(m metrics) float32 {
	if m.n == 0 {
		return m.base
	}
	return float32(m.n)*m.base + float32(m.n-1)*m.spacing
}

// panelHeight — постоянная высота подложки: иконки, промежутки, отступы и
// половина запаса под увеличение. Меняется только при смене настроек или
// числа иконок.
func panelHeight(m metrics) float32 {
	return baseContentHeight(m) + zoomReserve(m) + 2*m.pad
}

// restLayout возвращает верх и низ подложки в покое: панель стоит по центру
// рабочей области.
func restLayout(m metrics) (top, bottom float32) {
	h := panelHeight(m)
	top = (m.workH - h) / 2
	return top, top + h
}

// restContentTop возвращает верх стека иконок в покое: стек центрирован в
// подложке.
func restContentTop(m metrics, restTop float32) float32 {
	return restTop + (panelHeight(m)-baseContentHeight(m))/2
}

// slotCenterY возвращает центр слота index в раскладке в покое (рабочая
// область). Центры слотов закреплены и не зависят от размеров иконок.
func slotCenterY(m metrics, restTop float32, index int) float32 {
	return restContentTop(m, restTop) + m.base/2 + float32(index)*m.pitch()
}
