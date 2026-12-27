package datadoc

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// value is what a scalar's text is under an interpolation form: a literal, one whole reference, or text with
// references.
func value(text string, q lang.Quote, in catalog.Interp, scope uint32) (model.DataValue, []ref, error) {
	if q == lang.QuoteSingle || in == catalog.InterpNone {
		return model.ValueLiteral, nil, nil
	}
	var refs []ref
	whole := false
	switch in {
	case catalog.InterpShell:
		names, w, err := shellRefs(text)
		if err != nil {
			return 0, nil, err
		}
		whole = w
		for _, n := range names {
			refs = append(refs, ref{Cell: model.CellEnv, Name: n, Scope: scope})
		}
	case catalog.InterpKube:
		for _, n := range kubeRefs(text) {
			refs = append(refs, ref{Cell: model.CellEnv, Name: n, Scope: scope})
		}
		whole = len(refs) == 1 && text == "$("+refs[0].Name+")"
	case catalog.InterpActions:
		var open bool
		refs, whole, open = actionRefs(text, scope)
		if open {
			return model.ValueOpen, refs, nil
		}
	case catalog.InterpDocker:
		names, w, open := dockerRefs(text)
		if open {
			return model.ValueOpen, nil, nil
		}
		whole = w
		for _, n := range names { // a build argument's cell is settled by what precedes the instruction (applier.settle)
			refs = append(refs, ref{Cell: model.CellEnv, Name: n, Scope: scope})
		}
	case catalog.InterpUnit:
		return model.ValueOpen, nil, nil
	case catalog.InterpNone:
	}
	switch {
	case len(refs) == 0:
		return model.ValueLiteral, nil, nil
	case whole:
		return model.ValueRef, refs, nil
	}
	return model.ValueInterpolated, refs, nil
}

// shellRefs reads the $NAME and ${NAME…} references of text ($$ is a dollar); whole is true when the text is
// exactly one plain reference.
func shellRefs(text string) (names []string, whole bool, err error) {
	for i := 0; i < len(text); i++ {
		if text[i] != '$' || i+1 >= len(text) {
			continue
		}
		switch c := text[i+1]; {
		case c == '$':
			i++
		case c == '{':
			end := strings.IndexByte(text[i+2:], '}')
			if end < 0 {
				return nil, false, fmt.Errorf("an unterminated ${ at byte %d", i)
			}
			inner := text[i+2 : i+2+end]
			n := 0
			for n < len(inner) && nameByte(inner[n], n == 0) {
				n++
			}
			if n == 0 {
				return nil, false, fmt.Errorf("${%s} names no variable", inner)
			}
			names = append(names, inner[:n])
			if i == 0 && n == len(inner) && i+3+end == len(text) {
				whole = true
			}
			i += 2 + end
		case nameByte(c, true):
			j := i + 1
			for j < len(text) && nameByte(text[j], false) {
				j++
			}
			names = append(names, text[i+1:j])
			if i == 0 && j == len(text) {
				whole = true
			}
			i = j - 1
		}
	}
	return names, whole && len(names) == 1, nil
}

// namesIn are the variables text, which is not stored, refers to: those in braces, and those set tells of. whole is true when the text is
// one plain reference and nothing else. A brace that names no variable or does not end is a part of the text.
func namesIn(text string, set func(name string) bool) (names []string, whole bool) {
	name := func(s string) int {
		n := 0
		for n < len(s) && nameByte(s[n], n == 0) {
			n++
		}
		return n
	}
	for i := 0; i < len(text); i++ {
		if text[i] != '$' {
			continue
		}
		rest := text[i+1:]
		if strings.HasPrefix(rest, "$") {
			i++
			continue
		}
		if inner, brace := strings.CutPrefix(rest, "{"); brace {
			n, end := name(inner), strings.IndexByte(inner, '}')
			if n == 0 || end < n || end > n && strings.IndexByte(":-+?=", inner[n]) < 0 {
				continue
			}
			names = append(names, inner[:n])
			whole = i == 0 && end == n && end+3 == len(text)
			i += end + 2
			continue
		}
		n := name(rest)
		if alone := n > 0 && i == 0 && n+1 == len(text); alone || n > 0 && set(rest[:n]) {
			names, whole = append(names, rest[:n]), alone
		}
		i += n
	}
	return names, whole && len(names) == 1
}

// dockerRefs reads the references of a build file's value (catalog.InterpDocker), those inside a reference's default
// among them; whole is true when the text is exactly one plain reference, open when it holds a reference to no named
// variable ($1, $@).
func dockerRefs(text string) (names []string, whole, open bool) {
	name := func(s string) int {
		n := 0
		for n < len(s) && nameByte(s[n], n == 0) {
			n++
		}
		return n
	}
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '$':
			at := i + 1
			brace := strings.HasPrefix(text[at:], "{")
			if brace {
				at++
			}
			n := name(text[at:])
			if n == 0 {
				return nil, false, true
			}
			names = append(names, text[at:at+n])
			end := at + n
			if brace && strings.HasPrefix(text[end:], "}") {
				end++
			}
			whole = i == 0 && end == len(text)
			i = at + n - 1 // a default's own references follow
		}
	}
	return names, whole && len(names) == 1, false
}

// nameStart and nameRest are the bytes a variable name starts with and continues with (POSIX names).
const (
	nameStart = "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	nameRest  = nameStart + "0123456789"
)

func nameByte(c byte, first bool) bool {
	if first {
		return strings.IndexByte(nameStart, c) >= 0
	}
	return strings.IndexByte(nameRest, c) >= 0
}

// actionRefs reads the environment variables and secrets the ${{ }} expressions of text name; whole is true when the text
// is exactly one of them, open when an expression is anything else (or is not closed).
func actionRefs(text string, scope uint32) (refs []ref, whole, open bool) {
	rest := strings.TrimSpace(text)
	whole = strings.HasPrefix(rest, "${{") && strings.HasSuffix(rest, "}}")
	for {
		e, some, closed := shellline.NextExpression(rest)
		if !some {
			return refs, whole && len(refs) == 1 && !open, open
		}
		if !closed {
			return refs, false, true
		}
		named, sole := expressionRefs(e.Text, scope)
		refs, open, rest = append(refs, named...), open || !sole, rest[e.To:]
	}
}

// expressionRefs are the environment variables and secrets a workflow's expression names (env.NAME, secrets['NAME']);
// sole: the expression is one of them and nothing else. secrets with no name (toJSON(secrets)) names none.
func expressionRefs(expr string, scope uint32) (refs []ref, sole bool) {
	expr = strings.TrimSpace(expr)
	names, known := shellline.ExpressionNames(expr)
	for _, n := range names {
		if n.Name == "" {
			continue
		}
		switch n.Context {
		case "env":
			refs = append(refs, ref{Cell: model.CellEnv, Name: n.Name, Scope: scope})
		case "secrets":
			refs = append(refs, ref{Cell: model.CellObjectKey, Name: "secrets/" + n.Name, Scope: scope})
		default:
			continue
		}
		sole = known && n.From == 0 && n.To == len(expr)
	}
	return refs, sole
}

// condition reads the text of a condition, an expression whose marks may be left out: false, exactly, or open.
func condition(text string, scope uint32) (string, model.DataValue, []ref) {
	expr := strings.TrimSpace(text)
	if e, _, closed := shellline.NextExpression(expr); closed && e.From == 0 && e.To == len(expr) {
		expr = e.Text
	}
	if expr == "false" {
		return expr, model.ValueLiteral, nil
	}
	refs, _ := expressionRefs(expr, scope)
	return text, model.ValueOpen, refs
}

// kubeRefs reads the $(NAME) references of text ($$( is literal).
func kubeRefs(text string) []string {
	var out []string
	for i := 0; i+1 < len(text); i++ {
		if text[i] != '$' {
			continue
		}
		if text[i+1] == '$' {
			i++
			continue
		}
		if text[i+1] != '(' {
			continue
		}
		end := strings.IndexByte(text[i+2:], ')')
		if end < 0 {
			continue
		}
		if name := text[i+2 : i+2+end]; name != "" {
			out = append(out, name)
		}
		i += 2 + end
	}
	return out
}
