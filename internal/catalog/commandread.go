package catalog

import (
	"path"
	"slices"
	"strings"
)

// read is what the words after the rule's own say; packs takes what they say of packages, where it is asked for.
func (r *CommandRule) read(words []CommandWord, packs *[]CommandPackages) Command {
	if r.Keeps {
		return Command{}
	}
	if r.Targets {
		return r.targets(words)
	}
	var c Command
	var out, into *CommandWord
	var sources []CommandWord
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w.Text, "-") || w.Text == "-" {
			sources = append(sources, w)
			continue
		}
		name, value, joined := strings.Cut("-"+strings.TrimLeft(w.Text, "-"), "=")
		if v, given, next := r.into(w, words[i+1:]); given {
			into = &v
			if next {
				i++
			}
			continue
		}
		if !slices.Contains(r.Values, name) && name != r.Out && name != r.Dir {
			continue
		}
		v := CommandWord{Text: value, Exact: w.Exact}
		if !joined {
			i++
			if i == len(words) {
				break
			}
			v = words[i]
		}
		switch name {
		case r.Out:
			out = &v
		case r.Dir:
			if !v.Exact {
				v.Text = "$" // a directory the line does not say
			}
			c.Dir = v.Text
		}
	}
	if r.Each {
		for _, s := range sources {
			c.Files = append(c.Files, CommandFile{To: named(s)})
		}
		return c
	}
	if r.Writes {
		if into != nil {
			c.Files = append(c.Files, CommandFile{To: strings.TrimSuffix(into.Path(), "/") + "/"})
		} else if len(sources) > 0 {
			last := sources[len(sources)-1]
			f := CommandFile{To: last.Path()}
			if r.Copies && len(sources) == 2 && !strings.ContainsAny(sources[0].Text, "*?[{~`") && !slices.ContainsFunc(words, func(w CommandWord) bool {
				plain, _ := r.plain(w.Text)
				return len(w.Text) > 1 && w.Text[0] == '-' && !plain
			}) {
				f.From, f.Copy = sources[0].Path(), true
			}
			c.Files = append(c.Files, f)
		}
		return c
	}
	if len(sources) == 0 {
		sources = []CommandWord{{Text: ".", Exact: true}}
	}
	files := r.FileExt != "" && strings.HasSuffix(sources[0].Text, r.FileExt) // the files of one source
	if files {
		sources = sources[:1]
	}
	for _, s := range sources {
		local := s.Text == "." || s.Text == ".." || strings.HasPrefix(s.Text, "./") || strings.HasPrefix(s.Text, "../") || strings.HasPrefix(s.Text, "/")
		known := s.Exact && (local || files) && (r.Wildcard == "" || !strings.Contains(s.Text, r.Wildcard))
		f := CommandFile{}
		if known {
			f.From = s.Text
		}
		base := path.Base(path.Clean(s.Text))
		if files {
			base = strings.TrimSuffix(base, path.Ext(base))
		}
		sayable := known && base != "." && base != ".." && base != "/" && (!r.Major || !version(base))
		dir := ""
		switch {
		case out != nil && len(sources) == 1 && !strings.HasSuffix(out.Text, "/"):
			f.To = out.Path()
			c.Files = append(c.Files, f)
			continue
		case out != nil:
			dir = strings.TrimSuffix(out.Path(), "/") + "/"
		}
		if sayable {
			f.To = dir + base
		} else {
			f.To, f.From = dir, ""
			if packs != nil && dir != "" && s.Exact && local && !files {
				*packs = append(*packs, CommandPackages{File: len(c.Files), Word: s.Text, Form: r.PackageForm,
					Unsaid: slices.ContainsFunc(sources, func(w CommandWord) bool { return !w.Exact })})
			}
			if dir == "" {
				f.To = "./"
			}
		}
		c.Files = append(c.Files, f)
	}
	return c
}

// targets is the call of a tool that runs targets.
func (r *CommandRule) targets(words []CommandWord) Command {
	run := &CommandRun{Exact: true}
	c := Command{Runs: run}
	number := false // the word before may take a number
	for i := 0; i < len(words); i++ {
		w := words[i]
		run.Exact = run.Exact && w.Exact
		counts := number && strings.Trim(w.Text, "0123456789.") == ""
		number = false
		if counts {
			continue
		}
		if !strings.HasPrefix(w.Text, "-") {
			run.Args = append(run.Args, w.Text)
			continue
		}
		to := &c.Dir
		value, ok := strings.CutPrefix(w.Text, r.Dir)
		if !ok {
			to = &run.File
			value, ok = strings.CutPrefix(w.Text, r.File)
		}
		if !ok {
			var plain bool
			if plain, number = isNumber(r.Jobs, w.Text); plain {
				run.Args = append(run.Args, r.Jobs[0])
				continue
			}
			plain, number = r.plain(w.Text)
			run.Exact = run.Exact && plain
			continue
		}
		if value == "" && i+1 < len(words) {
			i++
			value, run.Exact = words[i].Text, run.Exact && words[i].Exact
		}
		run.Exact = run.Exact && *to == "" && value != "" // named twice: both count
		*to = value
	}
	return c
}

// plain reports a flag, or a cluster of short ones, that changes nothing a call writes; number, that a number may follow.
func (r *CommandRule) plain(flag string) (plain, number bool) {
	if is, next := isNumber(r.Number, flag); is {
		return true, next
	}
	if slices.Contains(r.Plain, flag) {
		return true, false
	}
	if strings.HasPrefix(flag, "--") || len(flag) < 2 {
		return false, false
	}
	for _, c := range flag[1:] {
		if !slices.Contains(r.Plain, "-"+string(c)) {
			return false, false
		}
	}
	return true, false
}

// isNumber reports that a word is one of the flags that take a number, joined to it or not; next, that the next word may be it.
func isNumber(flags []string, word string) (is, next bool) {
	name, _, _ := strings.Cut(word, "=")
	bare := strings.TrimRight(name, "0123456789")
	return slices.Contains(flags, bare), bare == word
}

// into is the directory a word gives by a flag of r.Into: joined to it (-t/x, --target-directory=/x), or the next word,
// also where the flag ends a cluster of short ones (-Dt /x).
func (r *CommandRule) into(w CommandWord, after []CommandWord) (v CommandWord, given, next bool) {
	for _, flag := range r.Into {
		value, joined := "", false
		switch long := strings.HasPrefix(flag, "--"); {
		case long:
			value, joined = strings.CutPrefix(w.Text, flag+"=")
			next = w.Text == flag
		case strings.HasPrefix(w.Text, "--"):
			continue
		default:
			value, joined = strings.CutPrefix(w.Text, flag)
			joined = joined && value != ""
			next = strings.HasSuffix(w.Text, flag[1:])
		}
		switch {
		case joined:
			return CommandWord{Text: value, Exact: w.Exact}, true, false
		case next && len(after) > 0:
			return after[0], true, true
		}
	}
	return v, false, false
}

// named is the path a word names, or the directory of the paths a pattern matches, a slash at its end.
func named(w CommandWord) string {
	if i := strings.IndexAny(w.Text, "*?[{"); !w.Exact && i >= 0 && !strings.Contains(w.Text[:i], "$") {
		return w.Text[:strings.LastIndexByte(w.Text[:i], '/')+1]
	}
	return w.Path()
}

// version reports the last element of a source that is a major version (v2): a file made is named after the one before.
func version(base string) bool {
	return len(base) > 1 && base[0] == 'v' && strings.Trim(base[1:], "0123456789") == ""
}
