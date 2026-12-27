package unitfile

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// longest is how many bytes a line may have, its continuations with it: past that the service manager reads no more of the
// file (systemd.syntax(7): 1 MB).
const longest = 1 << 20

// blank are the characters that count for nothing at the ends of a line, a name and a value.
const blank = " \t\r\n"

// eachLine gives do every line of src that states something, with its place: comments and empty lines are left out, and a line
// whose last character is a backslash goes on in the next one, whatever comments stand between. A line ends as the service
// manager's does, at a line feed, a carriage return or a NUL, or one of each.
func eachLine(src string, do func(text string, at model.Site) error) error {
	var whole strings.Builder
	start, more, marked := 0, false, false
	flush := func(end int) error {
		text := strings.Trim(whole.String(), blank)
		whole.Reset()
		more = false
		if text == "" {
			return nil
		}
		if !utf8.ValidString(text) {
			return fmt.Errorf("line %d: no UTF-8 text: the service manager does not load the unit", lineAt(src, start))
		}
		return do(text, model.Site{Start: uint32(start), End: uint32(end)})
	}
	for pos := 0; pos < len(src); {
		from := pos
		n := strings.IndexAny(src[pos:], "\n\r\x00")
		if n < 0 {
			n = len(src) - pos
		}
		l := src[pos : pos+n]
		pos += n
		for ended := ""; pos < len(src) && strings.IndexByte("\n\r\x00", src[pos]) >= 0 && strings.IndexByte(ended, src[pos]) < 0; pos++ {
			ended += src[pos : pos+1]
		}
		if !marked {
			l, marked = strings.CutPrefix(l, "\ufeff")
		}
		if t := strings.TrimLeft(l, blank); t != "" && (t[0] == '#' || t[0] == ';') {
			continue
		}
		if !more {
			start = from
		}
		if whole.Len()+len(l) > longest {
			return fmt.Errorf("line %d: more than %d bytes: the service manager reads no more of the file", lineAt(src, start), longest)
		}
		// The backslashes of what goes on were pairs, or the last one a space by now: only this part decides.
		odd := false
		for i := len(l) - 1; i >= 0 && l[i] == '\\'; i-- {
			odd = !odd
		}
		if odd {
			whole.WriteString(l[:len(l)-1])
			whole.WriteByte(' ')
			more = true
			continue
		}
		whole.WriteString(l)
		if err := flush(pos); err != nil {
			return err
		}
	}
	return flush(len(src))
}

// lineAt is the line byte at of src is in, from 1.
func lineAt(src string, at int) int { return 1 + strings.Count(src[:at], "\n") }
