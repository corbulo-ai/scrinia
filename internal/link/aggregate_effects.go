package link

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// labelFact is what the aggregate portion needs of one labelled call beside its label row: the labelled callee's
// package and, for an environment read whose rule names a key argument, how that key is written at the call.
type labelFact struct {
	lib    string
	hasKey bool
	state  model.KeyState
	text   string // KeyStateLiteral
	param  uint32 // KeyStateParameter
	arg    uint32 // the key operand's op; NoIndex when the call's arguments are not known
}

// opaqueLibrary is an opaque call whose not-modeled record names the member it calls by a package outside the
// repository (the file's import binds the qualifier to the package path): the callee has no declaration the unit
// can type, and the library is still named.
type opaqueLibrary struct {
	callable model.KeyHash
	op       uint32
	pkg      string
}

// tagFact is what the aggregate portion needs of one tag row: its file and whether the tag names the environment
// variable its field binds (an environment configuration rule with the name role: a default's literal or a prefix
// of the keys below the field is no variable name).
type tagFact struct {
	file uint32
	env  bool
}

// labelFactOf reads the fact of label k on op i of body f, a call of callee whose rules are es (the key argument of
// an environment read is named by the callee's wiring rule, which may be another rule than the one labelling it).
func labelFactOf(f *fn, i int, callee catalog.Callee, es []*catalog.Entry, k model.LabelKind) labelFact {
	lf := labelFact{lib: callee.Pkg, param: model.NoIndex, arg: model.NoIndex}
	if k != model.LabelEnvRead {
		return lf
	}
	for _, e := range es {
		for _, w := range e.Wiring {
			if w.Kind == catalog.WireConfigEnv && w.Path != nil && w.Path.Kind == model.PositionArg && !lf.hasKey {
				lf.hasKey, lf.state = true, model.KeyStateOther
				keyOperand(f.body, i, int(w.Path.Index), &lf)
			}
		}
	}
	return lf
}

// keyOperand states how argument arg of call op i is written in body b: a string constant, the body's own parameter
// read through a local nothing else writes (no assignment, no address taken, no closure capturing it), or anything
// else. Only what the op and its operand say is read: what a local holds beyond that is a value query's answer.
func keyOperand(b *model.Body, i, arg int, lf *labelFact) {
	o := &b.Ops
	if o.Kind[i] != model.OpCall {
		return // a call whose callee is a name only: its arguments are not stored as a call's
	}
	sp := o.Extra[i]
	if arg >= int(sp.N) {
		return
	}
	a := uint32(b.Operands[int(sp.Off)+arg])
	if a >= uint32(len(o.Kind)) {
		return
	}
	lf.arg = a
	if o.Kind[a] == model.OpLiteral {
		if lit := uint32(o.A[a]); lit < uint32(len(b.Lits.Kind)) && b.Lits.Kind[lit] == model.LitString {
			lf.state = model.KeyStateLiteral
			if t := b.Lits.Text[lit]; t != model.NoStr {
				lf.text = b.Strings.At(t)
			}
		}
		return
	}
	if o.Kind[a] != model.OpUse {
		return
	}
	local := o.A[a]
	position, isParam, written := uint32(0), false, false
	for j, k := range o.Kind {
		if k == model.OpParam && o.A[j] == local && model.ParamKind(o.Sub[j]) != model.ParamReceiver {
			position, isParam = uint32(o.B[j]), true
		}
		if k == model.OpDefine || k == model.OpAssign || k == model.OpAddrLocal {
			written = written || o.A[j] == local
		}
		if k == model.OpClosure {
			cs := o.Extra[j]
			for _, c := range b.Operands[cs.Off : cs.Off+cs.N] {
				written = written || c == local
			}
		}
	}
	if isParam && !written {
		lf.state, lf.param = model.KeyStateParameter, position
	}
}

// aggSite is one call op: its callable's unit-wide index and the op.
type aggSite struct{ callable, op uint32 }

// siteOf is the site of op of the callable with key, and the class of its file.
func (l *linker) siteOf(classes []model.CodeClass, key model.KeyHash, op uint32) (aggSite, model.CodeClass, error) {
	f, ok := l.agg.callables[key]
	idx, found := l.callable[key]
	if !ok || !found || int(f.file) >= len(classes) {
		return aggSite{}, 0, fmt.Errorf("%w: a labelled or calling op is in no callable of the unit's files", store.ErrCorrupt)
	}
	return aggSite{idx, op}, classes[f.file], nil
}

func sortSites(s []aggSite) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].callable != s[j].callable {
			return s[i].callable < s[j].callable
		}
		return s[i].op < s[j].op
	})
}

// effects builds the unit's effect rows, unclassified library rows, key-read rows and tag-key rows into p, from its
// label rows (with the facts read when each was made), its call rows and its tag rows; in interns the portion's
// strings.
func (l *linker) effects(classes []model.CodeClass, p *model.AggregatePortion, in *model.Interner) error {
	if len(l.labels) != len(l.out.Labels.Kind) || len(l.tagFacts) != len(l.out.Tags.Key) {
		return fmt.Errorf("%w: label or tag rows without their facts", store.ErrCorrupt)
	}
	type effectKey struct {
		class model.CodeClass
		kind  model.LabelKind
		lib   string
	}
	effects := map[effectKey]map[aggSite]bool{} // site → its callee identity is open
	labelled := map[aggSite]bool{}
	type keyRead struct {
		site  aggSite
		class model.CodeClass
		open  bool
		fact  labelFact
	}
	var reads []keyRead
	lb := &l.out.Labels
	for i, k := range lb.Kind {
		s, class, err := l.siteOf(classes, lb.Callable[i], lb.Op[i])
		if err != nil {
			return err
		}
		labelled[s] = true
		ek := effectKey{class, k, l.labels[i].lib}
		if effects[ek] == nil {
			effects[ek] = map[aggSite]bool{}
		}
		open := lb.Compl[i] != model.CompletenessExact
		effects[ek][s] = open
		if l.labels[i].hasKey {
			reads = append(reads, keyRead{site: s, class: class, open: open, fact: l.labels[i]})
		}
	}
	eks := make([]effectKey, 0, len(effects))
	for k := range effects {
		eks = append(eks, k)
	}
	sort.Slice(eks, func(i, j int) bool {
		a, b := eks[i], eks[j]
		if a.class != b.class {
			return a.class < b.class
		}
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		return a.lib < b.lib
	})
	e, es := &p.Effects, &p.EffectSites
	e.Off = []uint32{0}
	for _, k := range eks {
		sites := make([]aggSite, 0, len(effects[k]))
		for s := range effects[k] {
			sites = append(sites, s)
		}
		sortSites(sites)
		callables, open := map[uint32]bool{}, uint64(0)
		for _, s := range sites {
			callables[s.callable] = true
			x := uint8(0)
			if effects[k][s] {
				x = 1
				open++
			}
			es.Callable, es.Op, es.Open = append(es.Callable, s.callable), append(es.Op, s.op), append(es.Open, x)
		}
		e.Class, e.Kind, e.Library = append(e.Class, k.class), append(e.Kind, k.kind), append(e.Library, in.Intern(k.lib))
		e.Sites, e.Callables, e.Open = append(e.Sites, uint64(len(sites))), append(e.Callables, uint64(len(callables))), append(e.Open, open)
		e.Off = append(e.Off, uint32(len(es.Callable)))
	}
	if err := l.unclassified(classes, labelled, p, in); err != nil {
		return err
	}
	sort.Slice(reads, func(i, j int) bool {
		if reads[i].site.callable != reads[j].site.callable {
			return reads[i].site.callable < reads[j].site.callable
		}
		return reads[i].site.op < reads[j].site.op
	})
	kr := &p.KeyReads
	for _, r := range reads {
		text, open := model.NoStr, uint8(0)
		if r.fact.state == model.KeyStateLiteral {
			text = in.Intern(r.fact.text)
		}
		if r.open {
			open = 1
		}
		kr.Class, kr.State, kr.Text, kr.Param = append(kr.Class, r.class), append(kr.State, r.fact.state), append(kr.Text, text), append(kr.Param, r.fact.param)
		kr.Callable, kr.Op, kr.Arg = append(kr.Callable, r.site.callable), append(kr.Op, r.site.op), append(kr.Arg, r.fact.arg)
		kr.Library, kr.Open = append(kr.Library, in.Intern(r.fact.lib)), append(kr.Open, open)
	}
	if err := l.inputReads(classes, p); err != nil {
		return err
	}
	return l.tagKeys(classes, p, in)
}

// inputReads builds the input read rows: the unit's reads a member rule states come from outside the program, in
// (callable, op) order.
func (l *linker) inputReads(classes []model.CodeClass, p *model.AggregatePortion) error {
	type row struct {
		site   aggSite
		source model.InputSource
	}
	rows := make([]row, 0, len(l.inputs))
	for _, r := range l.inputs {
		s, _, err := l.siteOf(classes, r.callable, r.op)
		if err != nil {
			return err
		}
		rows = append(rows, row{s, r.source})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.site.callable != b.site.callable {
			return a.site.callable < b.site.callable
		}
		if a.site.op != b.site.op {
			return a.site.op < b.site.op
		}
		return a.source < b.source
	})
	ir := &p.Inputs
	for _, r := range rows {
		ir.Callable, ir.Op, ir.Source = append(ir.Callable, r.site.callable), append(ir.Op, r.site.op), append(ir.Source, r.source)
	}
	return nil
}

// unclassified builds the unclassified library rows: the unit's call ops reaching a library with no catalogue label
// on the op, by (class, callee package): its call rows to declarations outside the repository, and its opaque calls
// whose record names a member of such a package. A creation row is no call.
func (l *linker) unclassified(classes []model.CodeClass, labelled map[aggSite]bool, p *model.AggregatePortion, in *model.Interner) error {
	type key struct {
		class model.CodeClass
		lib   string
	}
	rows := map[key]map[aggSite]bool{}
	c := &l.out.Calls
	for i := range c.Kind {
		id := unitAt(&l.out.Units, &l.out.Strings, c.Dst[i].Unit)
		if (id.kind != model.LinkUnitLibrary && id.kind != model.LinkUnitMissing) || c.Aux[i]&model.AuxCreation != 0 {
			continue
		}
		s, class, err := l.siteOf(classes, c.Src[i].Key, c.Src[i].Sub)
		if err != nil {
			return err
		}
		if labelled[s] {
			continue
		}
		k := key{class, id.path}
		if rows[k] == nil {
			rows[k] = map[aggSite]bool{}
		}
		rows[k][s] = true
	}
	// A call of a member of a package the unit cannot type has no call row to a declaration; its not-modeled record
	// names the package.
	for _, o := range l.opaqueLibs {
		s, class, err := l.siteOf(classes, o.callable, o.op)
		if err != nil {
			return err
		}
		if labelled[s] {
			continue
		}
		k := key{class, o.pkg}
		if rows[k] == nil {
			rows[k] = map[aggSite]bool{}
		}
		rows[k][s] = true
	}
	keys := make([]key, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].class != keys[j].class {
			return keys[i].class < keys[j].class
		}
		return keys[i].lib < keys[j].lib
	})
	u := &p.Unclassified
	for _, k := range keys {
		u.Class, u.Library, u.Sites = append(u.Class, k.class), append(u.Library, in.Intern(k.lib)), append(u.Sites, uint64(len(rows[k])))
	}
	return nil
}

// tagKeys builds the tag-key rows: the unit's tag rows naming the environment variable of their field, with the
// default its default tag of the same package states, and those naming the prefix of the variables of the fields below
// their field.
func (l *linker) tagKeys(classes []model.CodeClass, p *model.AggregatePortion, in *model.Interner) error {
	type row struct {
		class      model.CodeClass
		key        string
		typ, field model.KeyHash
		role       model.TagRole
		def        string
		hasDef     bool
	}
	var rows []row
	tg := &l.out.Tags
	// the default each field's default tag states, per catalogue package (a field has one tag per tag key)
	type defKey struct {
		typ, field model.KeyHash
		fw         model.FrameworkID
	}
	defaults := map[defKey]string{}
	for i, role := range tg.Role {
		if role == model.TagDefault {
			defaults[defKey{tg.Type[i], tg.Field[i], tg.Framework[i]}] = l.out.Strings.At(tg.Value[i])
		}
	}
	for i, f := range l.tagFacts {
		if !f.env {
			continue
		}
		if int(f.file) >= len(classes) {
			return fmt.Errorf("%w: a tag is in no file of the unit", store.ErrCorrupt)
		}
		var d string
		var has bool
		if tg.Role[i] == model.TagName {
			d, has = defaults[defKey{tg.Type[i], tg.Field[i], tg.Framework[i]}]
		}
		rows = append(rows, row{classes[f.file], l.out.Strings.At(tg.Value[i]), tg.Type[i], tg.Field[i], tg.Role[i], d, has})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.class != b.class {
			return a.class < b.class
		}
		if a.key != b.key {
			return a.key < b.key
		}
		if c := bytes.Compare(a.typ[:], b.typ[:]); c != 0 {
			return c < 0
		}
		if c := bytes.Compare(a.field[:], b.field[:]); c != 0 {
			return c < 0
		}
		return a.role < b.role
	})
	t := &p.TagKeys
	for _, r := range rows {
		t.Class, t.Key, t.Type, t.Field = append(t.Class, r.class), append(t.Key, in.Intern(r.key)), append(t.Type, r.typ), append(t.Field, r.field)
		def := model.NoStr
		if r.hasDef {
			def = in.Intern(r.def)
		}
		t.Default, t.Role = append(t.Default, def), append(t.Role, r.role)
	}
	return nil
}
