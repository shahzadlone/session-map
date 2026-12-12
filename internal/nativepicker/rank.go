package nativepicker

import "encoding/binary"

// SetRank is applied before Build. Zero preserves alphabetical sibling order.
func (m *Model) SetRank(i int, rank uint16) {
	binary.LittleEndian.PutUint16(m.nodes[(i+1)*nodeBytes+34:], rank)
}
