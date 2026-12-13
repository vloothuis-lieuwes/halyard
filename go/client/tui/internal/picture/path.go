package picture

import (
	"math"
	"strconv"
	"strings"
)

// pathArgs is the number of arguments of each path command.
var pathArgs = map[byte]int{'m': 2, 'l': 2, 'h': 1, 'v': 1, 'c': 6, 's': 4, 'q': 4, 't': 2, 'a': 7, 'z': 0}

// pathData writes path data out again with one blank between all numbers
// and one command per set of arguments, as oksvg does not read packed
// data such as "a1 1 0 00.5.5". parts is the number of segments, reach an
// upper bound of the distance of any point from the origin. ok is false
// for data that is not path data or has numbers that are too large.
func pathData(d string) (out string, parts int, reach float64, ok bool) {
	var sb strings.Builder
	var args []float64
	var cmd byte
	rel := 0.0 // how far the relative commands so far may have moved
	for i := 0; ; {
		for i < len(d) && strings.IndexByte(" ,\t\r\n", d[i]) >= 0 {
			i++
		}
		if i == len(d) {
			break
		}
		if n, known := pathArgs[d[i]|0x20]; known && d[i] >= 'A' {
			if len(args) > 0 {
				return "", 0, 0, false
			}
			cmd = d[i]
			i++
			if n == 0 {
				sb.WriteByte(cmd)
				parts++
			}
			continue
		}
		low := cmd | 0x20
		need := pathArgs[low]
		if cmd == 0 || need == 0 {
			return "", 0, 0, false
		}
		j := number(d, i, low == 'a' && (len(args) == 3 || len(args) == 4))
		f, err := strconv.ParseFloat(d[i:j], 64)
		if err != nil || math.Abs(f) > maxCoord {
			return "", 0, 0, false
		}
		i = j
		if args = append(args, f); len(args) < need {
			continue
		}
		far := 0.0
		sb.WriteByte(cmd)
		for k, a := range args {
			if k > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(strconv.FormatFloat(a, 'f', -1, 64))
			far = max(far, math.Abs(a))
		}
		if cmd == low {
			rel += far
			far = 0
		}
		reach = max(reach, far)
		parts++
		args = args[:0]
		// More pairs after a move are lines.
		switch cmd {
		case 'm':
			cmd = 'l'
		case 'M':
			cmd = 'L'
		}
	}
	return sb.String(), parts, reach + rel, len(args) == 0 && parts > 0
}

// number returns the end of the number at i. A flag of an arc is one digit.
func number(d string, i int, flag bool) int {
	if flag {
		return i + 1
	}
	j, dot, exp := i, false, false
	for ; j < len(d); j++ {
		switch c := d[j]; {
		case c >= '0' && c <= '9':
		case (c == '-' || c == '+') && (j == i || d[j-1]|0x20 == 'e'):
		case c == '.' && !dot && !exp:
			dot = true
		case c|0x20 == 'e' && !exp && j > i:
			exp = true
		default:
			return max(j, i+1)
		}
	}
	return j
}
