package ai

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// answerStreamExtractor pulls the "answer" string out of the forced-JSON
// reply while it streams, so the student reads clean text instead of the JSON
// envelope. It emits nothing until the answer value starts and ignores
// everything after the answer's closing quote.
type answerStreamExtractor struct {
	pending string
	state   answerStreamState
	// highSurrogate holds a decoded \uD800-\uDBFF escape until its pair arrives.
	highSurrogate rune
}

type answerStreamState int

const (
	answerSeekKey answerStreamState = iota
	answerSeekValue
	answerInString
	answerDone
)

// answerKey is the JSON property whose value is shown to the student.
const answerKey = `"answer"`

// feed consumes one streamed chunk and returns the answer characters it
// completes. Chunks may split the key, an escape sequence, or a multi-byte
// character anywhere.
func (e *answerStreamExtractor) feed(chunk string) string {
	if e.state == answerDone {
		return ""
	}
	e.pending += chunk
	var out strings.Builder
	for e.pending != "" && e.state != answerDone {
		switch e.state {
		case answerSeekKey:
			idx := strings.Index(e.pending, answerKey)
			if idx < 0 {
				// Keep the tail that could still become the key.
				if keep := len(answerKey) - 1; len(e.pending) > keep {
					e.pending = e.pending[len(e.pending)-keep:]
				}
				return out.String()
			}
			e.pending = e.pending[idx+len(answerKey):]
			e.state = answerSeekValue
		case answerSeekValue:
			e.pending = strings.TrimLeft(e.pending, " \t\r\n")
			if e.pending == "" {
				return out.String()
			}
			if e.pending[0] == ':' {
				e.pending = strings.TrimLeft(e.pending[1:], " \t\r\n")
				if e.pending == "" {
					return out.String()
				}
			}
			if e.pending[0] != '"' {
				// Not the answer value shape we expect; stop rather than
				// mistake later text for the answer.
				e.state = answerDone
				return out.String()
			}
			e.pending = e.pending[1:]
			e.state = answerInString
		case answerInString:
			switch e.pending[0] {
			case '"':
				e.state = answerDone
				e.pending = ""
			case '\\':
				if !e.consumeEscape(&out) {
					return out.String()
				}
			default:
				if !utf8.FullRuneInString(e.pending) {
					// A multi-byte character split across chunks: wait.
					return out.String()
				}
				r, size := utf8.DecodeRuneInString(e.pending)
				e.emit(&out, r)
				e.pending = e.pending[size:]
			}
		}
	}
	return out.String()
}

// consumeEscape decodes the escape sequence at the front of pending. It
// returns false (and consumes nothing) when the sequence is still incomplete.
func (e *answerStreamExtractor) consumeEscape(out *strings.Builder) bool {
	if len(e.pending) < 2 {
		return false
	}
	esc := e.pending[1]
	if esc != 'u' {
		e.emit(out, simpleEscape(esc))
		e.pending = e.pending[2:]
		return true
	}
	if len(e.pending) < 6 {
		return false
	}
	n, err := strconv.ParseUint(e.pending[2:6], 16, 32)
	if err != nil {
		// Not a unicode escape: drop the backslash and keep the rest as text.
		e.pending = e.pending[1:]
		return true
	}
	e.emit(out, rune(n))
	e.pending = e.pending[6:]
	return true
}

// simpleEscape maps the one-character JSON escapes to their runes. For \" \\ \/
// the escaped character is itself.
func simpleEscape(esc byte) rune {
	switch esc {
	case 'n':
		return '\n'
	case 't':
		return '\t'
	case 'r':
		return '\r'
	case 'b':
		return '\b'
	case 'f':
		return '\f'
	default:
		return rune(esc)
	}
}

// emit appends r, joining UTF-16 surrogate pairs from \u escapes first.
func (e *answerStreamExtractor) emit(out *strings.Builder, r rune) {
	if e.highSurrogate != 0 {
		if r >= 0xDC00 && r <= 0xDFFF {
			out.WriteRune(utf16.DecodeRune(e.highSurrogate, r))
			e.highSurrogate = 0
			return
		}
		out.WriteRune(utf8.RuneError)
		e.highSurrogate = 0
	}
	if r >= 0xD800 && r <= 0xDBFF {
		e.highSurrogate = r
		return
	}
	out.WriteRune(r)
}
