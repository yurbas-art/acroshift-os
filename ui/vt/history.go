package vt10x

// History must be read while holding the terminal lock.
func (t *State) History() [][]Glyph { return t.history }
func (t *State) remember(rows []line) {
	for _, row := range rows {
		t.history = append(t.history, append([]Glyph(nil), row...))
	}
	if len(t.history) > 512 {
		t.history = t.history[len(t.history)-512:]
	}
}
