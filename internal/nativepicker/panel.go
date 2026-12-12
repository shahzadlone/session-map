package nativepicker

import (
	"encoding/binary"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Panel text includes observations from files and external services. Never
// pass control bytes, directional formatting or invalid UTF-8 to the painter.
func safePanelText(s string) string {
	if !utf8.ValidString(s) || strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return strconv.QuoteToASCII(s)
	}
	return s
}

func (m *Model) Panel(mode byte, title, footer string, rows ...string) {
	m.SetMode(mode)
	m.panelWidth = 0
	clear(m.panel)
	m.panel = append(m.panel[:0], safePanelText(title), safePanelText(footer))
	for _, row := range rows {
		m.panel = append(m.panel, safePanelText(row))
	}
	clear(m.state[272:282])
	m.state[4378] = 0
}

func (m *Model) PanelCursor() int     { return int(binary.LittleEndian.Uint32(m.state[268:])) }
func (m *Model) SelectPanelRow(i int) { binary.LittleEndian.PutUint32(m.state[268:], uint32(i)) }
func (m *Model) ReturnToOverview(on bool) {
	m.state[9] = 0
	if on {
		m.state[9] = 1
	}
}
func (m *Model) FieldValue() string {
	return string(m.state[282 : 282+int(binary.LittleEndian.Uint16(m.state[280:]))])
}

// Detail/review values wrap instead of truncating a digest, path or ID.
// Overview keeps one selectable line per entry; Enter gives wrapped detail.
func (m *Model) layoutPanel(width int) {
	values := m.panel
	if m.Mode() != Overview {
		values = make([]string, 2, len(m.panel))
		copy(values, m.panel[:2])
		for _, row := range m.panel[2:] {
			start, used := 0, 0
			for i, r := range row {
				cost := 1
				if r >= utf8.RuneSelf {
					cost = 2
				}
				if used+cost > width-1 {
					values = append(values, row[start:i])
					start, used = i, 0
				}
				used += cost
			}
			values = append(values, row[start:])
		}
	}
	m.SetFields(values...)
	binary.LittleEndian.PutUint32(m.state[276:], uint32(len(values)-2))
	m.panelWidth = width
}
