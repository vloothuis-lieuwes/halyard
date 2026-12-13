package picture

// Blocks is the kind of block characters a picture is drawn with. All
// divide a cell in two columns.
type Blocks int

const (
	// Quadrants have two rows of points per cell. Every font has them.
	Quadrants Blocks = iota
	// Sextants have three rows, of Unicode 13.
	Sextants
	// Octants have four rows, of Unicode 16.
	Octants
)

// blockKind is a kind with its characters by the points they fill. The
// lowest bit is the top left point, the next one the top right.
type blockKind struct {
	rows  int // of points per cell
	cellH int // pixels per cell, a multiple of rows
	chars []string
}

var blockKinds = [...]blockKind{
	Quadrants: {rows: 2, cellH: 16, chars: masks(4, 0, map[int]rune{
		0: ' ', 1: '▘', 2: '▝', 3: '▀', 4: '▖', 5: '▌', 6: '▞', 7: '▛',
		8: '▗', 9: '▚', 10: '▐', 11: '▜', 12: '▄', 13: '▙', 14: '▟', 15: '█',
	})},
	Sextants: {rows: 3, cellH: 15, chars: masks(6, 0x1FB00, map[int]rune{
		0: ' ', 0b010101: '▌', 0b101010: '▐', 0b111111: '█',
	})},
	Octants: {rows: 4, cellH: 16, chars: masks(8, 0x1CD00, map[int]rune{
		0: ' ', 0x0F: '▀', 0xF0: '▄', 0xFF: '█', 0x55: '▌', 0xAA: '▐',
		0x05: '▘', 0x0A: '▝', 0x50: '▖', 0xA0: '▗', 0xA5: '▚', 0x5A: '▞',
		0x5F: '▛', 0xAF: '▜', 0xF5: '▙', 0xFA: '▟',
		0x03: 0x1FB82, 0x3F: 0x1FB85, 0xC0: '▂', 0xFC: '▆',
		0x01: 0x1CEA8, 0x02: 0x1CEAB, 0x40: 0x1CEA3, 0x80: 0x1CEA0,
		0x14: 0x1FBE6, 0x28: 0x1FBE7,
	})},
}

// masks lists the characters of all masks of n points. Unicode encodes
// them from first on in the order of the masks, without the ones that older
// characters draw.
func masks(n int, first rune, older map[int]rune) []string {
	out := make([]string, 1<<n)
	for m := range out {
		r, ok := older[m]
		if !ok {
			r = first
			first++
		}
		out[m] = string(r)
	}
	return out
}
