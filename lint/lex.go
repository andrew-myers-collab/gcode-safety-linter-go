package lint

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLine is the longest line in characters. A longer line is GC001.
const MaxLine = 256

// letters holds the address letters that the linter reads.
const letters = "DFGHIJKMNPQRSTXYZ"

// Word is one address word, for example X-1.5 or G01.
type Word struct {
	Letter rune    // upper-case address letter
	Value  float64 // the number
	Text   string  // letter plus number as written, for messages
}

// Problem is a rule ID and a message from the lexer (GC001 or GC003).
type Problem struct {
	ID  string
	Msg string
}

// Line is the lexed form of one program line.
type Line struct {
	Words       []Word    // words in line order; N words are dropped
	Errors      []Problem // GC001 and GC003
	Unsupported []string  // GC090 kinds found on this line
}

// SplitLines splits text into lines. A line ends at "\n" or "\r\n".
// A final line ending does not make an extra empty line.
func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i := range parts {
		// Only a line that a "\n" ends can lose its "\r".
		if i < len(parts)-1 || strings.HasSuffix(text, "\n") {
			parts[i] = strings.TrimSuffix(parts[i], "\r")
		}
	}
	return parts
}

// stripComments removes ( ... ) comments (no nesting) and all text after ';'.
// The bool is false when a comment is not closed.
func stripComments(raw string) (string, bool) {
	var b strings.Builder
	inComment := false
loop:
	for _, c := range raw {
		switch {
		case inComment:
			inComment = c != ')'
		case c == '(':
			inComment = true
		case c == ';':
			break loop
		default:
			b.WriteRune(c)
		}
	}
	return b.String(), !inComment
}

// parseNumber reads a decimal number. An overflow gives +/-Inf, not an error.
func parseNumber(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	return v, true
}

// LexLine reads one raw program line.
func LexLine(raw string) Line {
	var out Line
	fail := func(id, msg string) Line {
		out.Errors = append(out.Errors, Problem{id, msg})
		return out
	}
	if utf8.RuneCountInString(raw) > MaxLine {
		return fail("GC001", fmt.Sprintf("line is longer than %d characters", MaxLine))
	}
	text, closed := stripComments(raw)
	if !closed {
		return fail("GC001", "comment is not closed")
	}

	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "%") {
		return out
	}
	// Block delete '/': the switch is assumed off, so the line runs.
	body := strings.TrimPrefix(trimmed, "/")
	if strings.ContainsRune(body, '#') {
		out.Unsupported = append(out.Unsupported, "macro variable (#)")
		return out
	}

	// Spaces are allowed between and inside words.
	var chars []rune
	for _, c := range body {
		if !unicode.IsSpace(c) {
			chars = append(chars, c)
		}
	}
	for i := 0; i < len(chars); {
		letter := chars[i]
		if letter >= 'a' && letter <= 'z' {
			letter -= 'a' - 'A'
		}
		if !strings.ContainsRune(letters, letter) {
			if letter == 'O' && len(out.Words) == 0 {
				out.Unsupported = append(out.Unsupported, "O-word program number or O-call")
				return out
			}
			if letter >= 'A' && letter <= 'Z' {
				return fail("GC001", fmt.Sprintf("address letter %c is not supported", letter))
			}
			return fail("GC001", fmt.Sprintf("text '%s' is not a word", string(chars[i:])))
		}
		i++
		start := i
		if i < len(chars) && (chars[i] == '+' || chars[i] == '-') {
			i++
		}
		digits, dots := 0, 0
		for ; i < len(chars) && (chars[i] == '.' || (chars[i] >= '0' && chars[i] <= '9')); i++ {
			if chars[i] == '.' {
				dots++
			} else {
				digits++
			}
		}
		num := string(chars[start:i])
		value, ok := parseNumber(num)
		if !ok || digits == 0 || dots > 1 {
			return fail("GC001", fmt.Sprintf("bad number '%s' after %c", num, letter))
		}
		if letter != 'N' {
			out.Words = append(out.Words, Word{letter, value, string(letter) + num})
		}
	}

	if msg, dup := findDuplicate(out.Words); dup {
		out.Errors = append(out.Errors, Problem{"GC003", msg})
	}
	return out
}

// findDuplicate finds two words of one letter, or two G/M codes of one modal group.
func findDuplicate(words []Word) (string, bool) {
	for a, wa := range words {
		for _, wb := range words[a+1:] {
			if wa.Letter != wb.Letter {
				continue
			}
			if wa.Letter != 'G' && wa.Letter != 'M' {
				return fmt.Sprintf("two %c words on one line", wa.Letter), true
			}
			ga, okA := ModalGroup(wa.Letter, wa.Value)
			gb, okB := ModalGroup(wb.Letter, wb.Value)
			if okA && okB && ga == gb {
				return fmt.Sprintf("%s and %s are in the same modal group", wa.Text, wb.Text), true
			}
		}
	}
	return "", false
}

// CodeNumber returns the code number of a G or M word when it is a whole number 0 to 999.
func CodeNumber(v float64) (int, bool) {
	if v >= 0 && v < 1000 && v == math.Trunc(v) {
		return int(v), true
	}
	return 0, false
}

// ModalGroup gives the modal group of a G or M code (after NIST RS274NGC).
// M groups start at 100.
func ModalGroup(letter rune, v float64) (int, bool) {
	c, ok := CodeNumber(v)
	if !ok {
		return 0, false
	}
	if letter == 'G' {
		switch {
		case c == 4:
			return 0, true
		case c <= 3, c >= 80 && c <= 83:
			return 1, true
		case c >= 17 && c <= 19:
			return 2, true
		case c == 90 || c == 91:
			return 3, true
		case c >= 93 && c <= 95:
			return 5, true
		case c == 20 || c == 21:
			return 6, true
		case c >= 40 && c <= 42:
			return 7, true
		case c == 43 || c == 49:
			return 8, true
		case c >= 54 && c <= 59:
			return 12, true
		}
		return 0, false
	}
	switch {
	case c <= 2 || c == 30:
		return 104, true
	case c == 6:
		return 106, true
	case c >= 3 && c <= 5:
		return 107, true
	case c >= 7 && c <= 9:
		return 108, true
	case c == 98 || c == 99:
		return 110, true
	}
	return 0, false
}
