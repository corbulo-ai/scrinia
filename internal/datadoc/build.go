package datadoc

import (
	"cmp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// makes adds what the command n does to the files of its stage, by the rules of entry form e (buildstep.Kept), and the command itself where
// it does more than that (buildstep.Besides), without its secrets, as its words are kept for that alone: n is a map of dir, words, into, sets, prints and perhaps.
func (a *applier) makes(r *catalog.DocRule, e *catalog.DocEntry, n *lang.DataNode, scope uint32) error {
	if err := a.claim(n); err != nil {
		return err
	}
	words := func(key string) []catalog.CommandWord {
		list, ok := n.Member(key)
		if !ok {
			return nil
		}
		out := make([]catalog.CommandWord, len(list.Members))
		for i, w := range list.Members {
			out[i] = catalog.CommandWord{Text: w.Text, Exact: w.Quote == lang.QuoteSingle}
		}
		return out
	}
	l := &buildstep.Command{Words: words("words"), Into: words("into"), Sets: words("sets")}
	if d, ok := n.Member("dir"); ok {
		l.Dir = d.Text
	}
	_, l.Perhaps = n.Member("perhaps")
	if w, ok := n.Member("prints"); ok { // the one of into that takes what it prints
		l.Prints = 1 + slices.IndexFunc(l.Into, func(x catalog.CommandWord) bool { return x.Text == w.Text })
	}
	effects := buildstep.Kept(e.Commands, l)
	kept := false // the first effect is the command itself, beside what it does to the files
	if !buildstep.Hands(effects) {
		it := buildstep.Effect{To: cmp.Or(l.Dir, buildstep.UnsaidDir), May: l.Perhaps}
		switch does := buildstep.BesidesOf(e.Commands, l); {
		case does.Unread: // one word that is not known stands for it
			it.Words = []catalog.CommandWord{{Text: buildstep.AnyFile}}
		case does.Chain || does.Container || does.Setting:
			it.Words, it.Sets = withoutSecrets(a.b.commands, l.Words), withoutSecrets(a.b.commands, l.Sets)
		}
		if kept = it.Words != nil; kept {
			effects = slices.Insert(effects, 0, it)
		}
	}
	for i, x := range effects {
		out := entry{Scope: scope, Path: x.To, Key: x.To, Role: e.Role, Value: model.ValueLiteral, Lit: a.b.Lit(x.From), Site: n.Site, Rule: r.RuleRef()}
		sets := func() {
			for _, w := range x.Sets {
				name, value, _ := strings.Cut(w.Text, "=")
				if !w.Exact {
					value = buildstep.AnyFile // a dollar: not known
				}
				out.Refs = append(out.Refs, ref{Cell: model.CellEnv, Name: name + "=" + value, Scope: scope})
			}
		}
		switch {
		case x.Words != nil:
			out.Role, out.Lit = model.KeyRunsTarget, a.b.Lit("")
			if x.May {
				out.Value = model.ValueOpen
			}
			for _, w := range x.Words {
				out.Refs = append(out.Refs, ref{Cell: model.CellCommand, Name: buildstep.WordText(w), Scope: scope})
			}
			if i == 0 && kept && l.Prints > 0 {
				out.Refs = append(out.Refs, ref{Cell: model.CellFile, Name: buildstep.WordText(l.Into[l.Prints-1]), Scope: scope})
			}
			sets()
		case x.Run != nil:
			out.Role, out.Lit = model.KeyRunsTarget, a.b.Lit(x.Run.File)
			for _, w := range x.Run.Args {
				out.Refs = append(out.Refs, ref{Cell: model.CellMake, Name: w, Scope: scope})
			}
			sets()
		case x.Adds:
			out.Role, out.Value, out.Lit = model.KeyMayMake, model.ValueNone, model.NoLit
		case x.May:
			out.Role, out.Value = model.KeyMayMake, model.ValueOpen
		case x.From == "":
			out.Value = model.ValueOpen
		case x.Copy: // the path itself, not what is made of it
			out.Refs = []ref{{Cell: model.CellFile, Name: x.From, Scope: scope}}
		}
		a.out = append(a.out, out)
	}
	return nil
}

// withoutSecrets are the words ws of a command without the secrets that options say it is given, nor what a here-document in them holds.
func withoutSecrets(options withheld.Options, ws []catalog.CommandWord) []catalog.CommandWord {
	texts := make([]string, len(ws))
	for i, w := range ws {
		texts[i] = shellline.WithoutHeres(w.Text, withheld.Mark, false, withheld.Left)
	}
	out := slices.Clone(ws)
	for i, text := range options.Words(nil, texts) {
		out[i].Text = text
	}
	return out
}

// brings adds the path the instruction of n (a map of source, to, from and except) brings.
func (a *applier) brings(r *catalog.DocRule, e *catalog.DocEntry, n *lang.DataNode, scope uint32) error {
	if err := a.claim(n); err != nil {
		return err
	}
	source, ok := n.Member("source")
	to, ok2 := n.Member("to")
	if !ok || !ok2 {
		return nil
	}
	key := to.Text
	if to.Quote != lang.QuoteSingle && !strings.Contains(key, "$") {
		key = buildstep.UnsaidDir + "/" + key
	}
	out := entry{Scope: scope, Path: key, Key: key, Role: e.Role, Value: model.ValueLiteral, Lit: a.b.Lit(source.Text), Site: n.Site, Rule: r.RuleRef()}
	if source.Quote != lang.QuoteSingle {
		out.Value = model.ValueOpen
	}
	if from, ok := n.Member("from"); ok {
		out.Refs = []ref{{Cell: model.CellImage, Name: from.Text, Scope: scope}}
		if from.Quote != lang.QuoteSingle {
			out.Value = model.ValueOpen
		}
	}
	if except, ok := n.Member("except"); ok {
		for _, m := range except.Members {
			out.Refs = append(out.Refs, ref{Cell: model.CellFile, Name: m.Text, Scope: scope})
		}
	}
	a.out = append(a.out, out)
	return nil
}

// makefile adds the rows of a makefile's root n (lang/makefile Parse), all as written: its variables, the lines that may
// set anything, and per target a scope with what it needs, its own variables and its recipe's lines.
func (a *applier) makefile(r *catalog.DocRule, n *lang.DataNode, scope uint32) error {
	for _, m := range n.Members { // each is read whole: nothing below it is a data key
		if err := a.claim(m); err != nil {
			return err
		}
	}
	text := func(n *lang.DataNode, key string) string {
		m, ok := n.Member(key)
		if !ok {
			return ""
		}
		return m.Text
	}
	each := func(n *lang.DataNode, key string, do func(*lang.DataNode)) {
		if l, ok := n.Member(key); ok {
			for _, m := range l.Members {
				do(m)
			}
		}
	}
	row := func(scope uint32, key, path string, role model.KeyRole, m *lang.DataNode) *entry {
		a.out = append(a.out, entry{Scope: scope, Path: path, Key: key, Role: role, Value: model.ValueNone, Lit: model.NoLit, Site: m.Site, Rule: r.RuleRef()})
		return &a.out[len(a.out)-1]
	}
	stated := func(e *entry, value string, sure bool) {
		e.Value, e.Lit = model.ValueLiteral, a.b.Lit(value)
		if !sure {
			e.Value = model.ValueOpen
		}
	}
	variables := func(n *lang.DataNode, scope uint32) {
		each(n, "variables", func(v *lang.DataNode) {
			name := text(v, "name")
			if name == "" {
				return
			}
			path := name + " " + text(v, "op")
			if as := text(v, "as"); as != "" {
				path += " " + as
			}
			e := row(scope, name, path, model.KeySets, v)
			e.Cell = model.CellMake
			_, when := v.Member("when")
			stated(e, text(v, "value"), !when)
		})
	}
	variables(n, scope)
	each(n, "exports", func(v *lang.DataNode) {
		name, op := text(v, "name"), text(v, "op")
		e := row(scope, name, name+" "+op, model.KeySets, v)
		e.Cell = model.CellMake
		_, when := v.Member("when")
		stated(e, op, !when)
	})
	each(n, "conditions", func(v *lang.DataNode) {
		word, _, _ := strings.Cut(v.Text, " ")
		if v.Key != "" { // a line that prints a message, or exports
			word = v.Key
		}
		e := row(scope, word, word+" if", model.KeySets, v)
		e.Cell = model.CellMake
		stated(e, v.Text, true)
	})
	each(n, "unread", func(m *lang.DataNode) {
		e := row(scope, "", m.Text, model.KeyImportsAll, m)
		e.Refs = []ref{{Cell: model.CellMake, Name: m.Text, Scope: scope}}
		if m.Quote != lang.QuoteSingle { // below a conditional
			stated(e, m.Text, false)
		}
	})
	each(n, "prefix", func(m *lang.DataNode) {
		name, _, _ := strings.Cut(m.Text, " ")
		e := row(scope, name, name+" prefix", model.KeySets, m)
		e.Cell = model.CellMake
		stated(e, m.Text, true)
	})
	each(n, "targets", func(t *lang.DataNode) {
		name := text(t, "name")
		at := a.b.Scope(model.DataScopeTarget, scope, name, 0, t.Site)
		path := name
		if op := text(t, "op"); op != "" { // two colons
			path += " " + op
		}
		e := row(at, name, path, model.KeyTarget, t)
		if when, ok := t.Member("when"); ok {
			stated(e, when.Text, false)
		}
		each(t, "needs", func(m *lang.DataNode) { row(at, m.Text, m.Text, model.KeyNeeds, m) })
		variables(t, at)
		each(t, "recipe", func(m *lang.DataNode) {
			stated(row(at, name, name, model.KeyRecipe, m), m.Text, m.Quote == lang.QuoteSingle)
		})
	})
	return nil
}

// script adds the rows of a shell script's root n (lang/shellscript Read): a scope for the script, and in it a row for each
// command, in the script's order.
func (a *applier) script(r *catalog.DocRule, n *lang.DataNode, scope uint32) error {
	for _, m := range n.Members { // each is read whole: nothing below it is a data key
		if err := a.claim(m); err != nil {
			return err
		}
	}
	shell := ""
	if m, ok := n.Member("shell"); ok {
		shell = m.Text
	}
	at := a.b.Scope(model.DataScopeScript, scope, shell, 0, n.Site)
	commands, ok := n.Member("commands")
	if !ok {
		return nil
	}
	for _, m := range commands.Members {
		a.out = append(a.out, entry{Scope: at, Path: commands.Key, Key: commands.Key, Role: model.KeyRecipe, Value: model.ValueLiteral, Lit: a.b.Lit(m.Text), Site: m.Site, Rule: r.RuleRef()})
	}
	return nil
}
