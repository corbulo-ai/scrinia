package shellline

import "strings"

// Mentions reports that a shell's text names variable name other than to read it: it may set it.
func Mentions(text, name string) bool { return len(mentioned(text, name)) > 0 }

// nameAfter and nameBefore are what may stand before and after the name of a variable something sets.
const nameAfter, nameBefore = " \t\n;&|(`\"'", " \t\n;&|)`\"'=+["

// mentioned are the places after each mention of name in text that does not read it.
func mentioned(text, name string) (after []int) {
	if name == "" {
		return nil
	}
	for at := 0; ; {
		i := strings.Index(text[at:], name)
		if i < 0 {
			return after
		}
		from, to := at+i, at+i+len(name)
		at = to
		before := text[:from]
		if strings.TrimRight(before, nameFirst+digits) != before || strings.TrimLeft(text[to:], nameFirst+digits) != text[to:] {
			continue // a part of another name
		}
		if from > 0 && !strings.ContainsRune(nameAfter, rune(text[from-1])) || to < len(text) && !strings.ContainsRune(nameBefore, rune(text[to])) {
			continue // a part of another word (/a/NAME/b), or read
		}
		after = append(after, to)
	}
}

// ArrayWords are the words the array the word "${NAME[@]}" stands for may hold, by the text of the lines, each once however often one is added;
// known is false for another word, or an array something but NAME=(…) and NAME+=(…) of plain words sets.
func ArrayWords(text, word string) (words []string, known bool) {
	name, is := strings.CutPrefix(word, "${")
	name, all := strings.CutSuffix(name, "[@]}")
	if !is || !all || !IsName(name) {
		return nil, false
	}
	set := false
	for _, at := range mentioned(text, name) {
		rest := strings.TrimPrefix(text[at:], "+")
		rest, opens := strings.CutPrefix(rest, "=(")
		in, _, closes := strings.Cut(rest, ")")
		if !opens || !closes || strings.ContainsAny(in, "(`'\\#") {
			return nil, false
		}
		for _, w := range strings.Fields(in) {
			inner := strings.TrimSuffix(strings.TrimPrefix(w, `"`), `"`)
			if quotes := strings.Count(w, `"`); quotes != 0 && (quotes != 2 || len(inner) != len(w)-2) {
				return nil, false
			}
			words = append(words, inner)
		}
		set = true
	}
	return words, set
}
