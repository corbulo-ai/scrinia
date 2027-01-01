package ruby

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What Active Record runs beside the statement of a call that loads, saves or ends a record (activerecord 8 callbacks.rb,
// transactions.rb, autosave_association.rb, associations/builder/*.rb, activemodel validations.rb and callbacks.rb): the
// callbacks and validations that the record's class, the classes above it and their concerns declare, and what its
// associations do to the rows that depend on it. They are read here for each model, and what one kind of call runs is a
// method of the model, written nowhere in the program, which calls them in their order; the call is given it, and its rule
// (catalog/activerecord) says that the library runs it. Where a gem's module or class method takes part, which may add
// callbacks of its own, the method calls it by its name: a call of which nothing is known.
//
// Left out: the associated records that are new or changed as their owner is saved, which are saved with it.

// The moments of a record's life that have callbacks, as define_model_callbacks names them; validate is the check itself.
const (
	atInitialize = "initialize"
	atFind       = "find"
	atValidation = "validation"
	atValidate   = "validate"
	atSave       = "save"
	atCreate     = "create"
	atUpdate     = "update"
	atDestroy    = "destroy"
	atTouch      = "touch"
	atCommit     = "commit"
	atRollback   = "rollback"
	atAny        = "" // a gem's: whenever it isn't known to have no part (gemMacros)
)

// duty is one thing the library runs of a class for a record.
type duty struct {
	phase, event string   // before, around or after; the moment
	only         []string // the actions it is for: create, update or destroy (nil: all)
	key          string   // what tells it from others, by which one is skipped
	n            *Node    // the call that states it
	conds        []filterCond
	at           grapeAt
	call         func(k maker) *Node // what runs
	method       string              // the method of the record that this is ("": something else)
}

// callbackCalls are the class methods that add a callback: before_save, after_create_commit, …
var callbackCalls = func() map[string]duty {
	out := map[string]duty{}
	for _, phase := range []string{"before", "around", "after"} {
		for _, event := range []string{atSave, atCreate, atUpdate, atDestroy} {
			out[phase+"_"+event] = duty{phase: phase, event: event}
		}
	}
	for _, name := range []string{"before_validation", "after_validation", "after_initialize", "after_find", "after_touch", "before_commit", "after_commit",
		"after_rollback"} {
		phase, event, _ := strings.Cut(name, "_")
		out[name] = duty{phase: phase, event: event}
	}
	for event, only := range map[string][]string{atSave: {atCreate, atUpdate}, atCreate: {atCreate}, atUpdate: {atUpdate}, atDestroy: {atDestroy}} {
		out["after_"+event+"_commit"] = duty{phase: "after", event: atCommit, only: only}
	}
	return out
}()

// gemMacros are the class methods of gems that add callbacks to a model, with the moments they have no part in: state_machines
// (state_machines-activerecord integrations/active_record.rb: an initial state, transitions around a save), CarrierWave
// (orm/activerecord.rb: the file is stored after a save and removed after the row's end), Devise (models/*.rb:
// before_validation, before_update, after_commit), Active Storage and Action Text (attached/model.rb, has_rich_text).
var gemMacros = map[string][]string{
	"state_machine":     {atFind, atDestroy, atTouch},
	"mount_uploader":    {atInitialize, atFind, atTouch},
	"mount_uploaders":   {atInitialize, atFind, atTouch},
	"devise":            {atInitialize, atFind, atDestroy, atTouch},
	"has_one_attached":  {atInitialize, atFind, atTouch},
	"has_many_attached": {atInitialize, atFind, atTouch},
	"has_rich_text":     {atInitialize, atFind},
}

// quietMacros are the class methods that a model's body calls and that add no callback: Ruby's own, those of Rails, and of
// gems that only define readers and writers.
var quietMacros = func() map[string]bool {
	out := map[string]bool{}
	for _, name := range strings.Fields(`private public protected private_class_method public_class_method private_constant public_constant
		module_function attr attr_reader attr_writer attr_accessor alias_method define_method undef_method remove_method include extend prepend
		require require_relative require_dependency autoload const_set class_eval class_exec instance_eval freeze raise puts warn binding lambda proc
		def_delegator def_delegators instance_delegate deprecate_constant refine using ruby2_keywords attr_internal send public_send class_variable_set
		instance_variable_set singleton_class block_given? loop format sprintf
		included class_methods prepended with_options
		scope default_scope enum attribute attribute_method attributes_for_inspect alias_attribute attr_readonly serialize store store_accessor
		belongs_to has_one has_many has_and_belongs_to_many accepts_nested_attributes_for delegate delegate_missing_to composed_of
		validates validates! validate validates_with validates_each validates_associated validates_presence_of validates_absence_of validates_length_of
		validates_size_of validates_numericality_of validates_inclusion_of validates_exclusion_of validates_format_of validates_uniqueness_of
		validates_confirmation_of validates_acceptance_of validates_comparison_of
		skip_callback set_callback reset_callbacks define_model_callbacks define_callbacks
		class_attribute cattr_accessor cattr_reader cattr_writer mattr_accessor mattr_reader mattr_writer thread_mattr_accessor thread_cattr_accessor
		has_secure_password has_secure_token generates_token_for encrypts normalizes signed_id_verifier_secret filter_attributes
		connects_to connected_to establish_connection primary_abstract_class table_name_prefix query_constraints ignored_columns
		attribute_method_prefix attribute_method_suffix attribute_method_affix define_attribute_methods define_attribute_method
		rescue_from concerning concern helper url_helpers deprecate alias_method_chain self_and_descendants implicit_order_column delegated_type
		ignore_column ignore_columns jsonb_accessor chronic_duration_attr paginates_per max_paginates_per attr_encrypted enumerize friendly_id
		sig ransack_alias ransacker human_attribute_name counter_culture_fix_counts`) {
		out[name] = true
	}
	for name := range callbackCalls {
		out[name] = true
	}
	return out
}()

// quietModule reports a library class or module that adds no callback to a model that has it: Ruby's own and Rails'.
func quietModule(lib string) bool {
	of, _, _ := strings.Cut(strings.TrimPrefix(lib, "#<Class:"), "::")
	of = strings.TrimSuffix(of, ">")
	switch of {
	case "Object", "Kernel", "BasicObject", "Module", "Class", "Comparable", "Enumerable", "Forwardable", "SingleForwardable", "Singleton",
		"MonitorMixin", "Observable", "ObjectSpace", "ERB", "CGI", "FileUtils", "ActiveRecord", "ActiveModel", "ActiveSupport", "ActionView", "ActionDispatch",
		"GlobalID", "Rails", "JSON", "URI":
		return true
	}
	return false
}

// builtInChecks are the options of validates that Rails itself answers.
var builtInChecks = map[string]bool{"presence": true, "absence": true, "length": true, "size": true, "numericality": true, "inclusion": true, "exclusion": true,
	"format": true, "confirmation": true, "acceptance": true, "comparison": true, "associated": true, "if": true, "unless": true, "on": true,
	"allow_nil": true, "allow_blank": true, "strict": true, "message": true}

// moments are the kinds of work a call has the library do beside its statement, and what each runs in order.
var moments = map[string]struct {
	actions []string
	runs    [][2]string // phase and event
}{
	"new":    {runs: [][2]string{{"after", atInitialize}}},
	"load":   {runs: [][2]string{{"after", atFind}, {"after", atInitialize}}},
	"touch":  {actions: []string{atUpdate}, runs: [][2]string{{"after", atTouch}, {"before", atCommit}, {"after", atCommit}, {"after", atRollback}}},
	"save":   {actions: []string{atCreate, atUpdate}, runs: aroundWrite(atSave, atCreate, atUpdate)},
	"create": {actions: []string{atCreate}, runs: aroundWrite(atSave, atCreate)},
	"update": {actions: []string{atUpdate}, runs: aroundWrite(atSave, atUpdate)},
	"destroy": {actions: []string{atDestroy}, runs: [][2]string{{"before", atDestroy}, {"around", atDestroy}, {"after", atDestroy},
		{"before", atCommit}, {"after", atCommit}, {"after", atRollback}}},
	"save validation":   {actions: []string{atCreate, atUpdate}, runs: checks},
	"create validation": {actions: []string{atCreate}, runs: checks},
	"update validation": {actions: []string{atUpdate}, runs: checks},
}

// momentNames are the names of moments, a wider one before those it holds: of equal ones the first is made.
var momentNames = []string{"load", "new", "save validation", "create validation", "update validation", "save", "create", "update", "destroy", "touch"}

var checks = [][2]string{{"before", atValidation}, {"", atValidate}, {"after", atValidation}}

// aroundWrite is what runs around the writing of a row, saved being save and what is inside of it.
func aroundWrite(save string, inside ...string) (out [][2]string) {
	out = append(out, [2]string{"before", save}, [2]string{"around", save})
	for _, phase := range []string{"before", "around", "after"} {
		for _, event := range inside {
			out = append(out, [2]string{phase, event})
		}
	}
	return append(out, [][2]string{{"after", save}, {"before", atCommit}, {"after", atCommit}, {"after", atRollback}}...)
}

// recordRuns are the moments of each call on a model, a relation or a record that has any. Those that only send their
// statement are not among them (relation.rb "without instantiating", persistence.rb "skips callbacks").
var recordRuns = func() map[string][]string {
	out := map[string][]string{
		"find_or_initialize_by": {"load"}, "touch": {"touch"}, "destroy": {"destroy"}, "destroy!": {"destroy"},
		"destroy_all": {"load", "destroy"}, "destroy_by": {"load", "destroy"}, "not": {"load"}, "where": {"load"},
		"update_attribute": {"update"}, "toggle!": {"update"},
	}
	for _, name := range strings.Fields("find find_by find_by! find_by_id first first! last last! take take! find_each find_in_batches to_a load each map sole find_sole_by") {
		out[name] = []string{"load"}
	}
	for name := range chaining {
		out[name] = []string{"load"}
	}
	for name := range narrowing {
		out[name] = []string{"load"}
	}
	for _, bang := range []string{"", "!"} {
		out["create"+bang] = []string{"new", "create validation", "create"}
		out["find_or_create_by"+bang] = []string{"load", "create validation", "create"}
		out["create_or_find_by"+bang] = []string{"load", "create validation", "create"}
		out["save"+bang] = []string{"save validation", "save"}
		out["update"+bang] = []string{"update validation", "update"}
	}
	out["update_attribute!"] = out["update!"]
	return out
}()

// The keyword arguments that a call is given its callbacks as, which no Ruby program writes: by the place in recordRuns, and that its
// class isn't known (catalog/activerecord).
var runsKeywords = []string{"runs first", "runs second", "runs third"}

const runsUnknown = "runs of a class not known"

// callbacks are what the program's models run.
type callbacks struct {
	u      *unit
	duties map[*ns][]duty
	made   map[*ns]map[string]*method // by moment (nil: nothing runs)
	any    map[*ns]map[string]*method // the same for a record that may be of a class below
	blocks map[blockKey]*method
	below  map[*ns][]*ns        // the models that derive from one, at any distance
	own    map[string][]*method // the program's methods by name
	custom map[string]bool      // callbacks of the program's own moments (define_model_callbacks)
	mixed  map[*ns]bool         // the modules that a model mixes in by their name
	mixins map[*ns][]duty       // what methods of the program that mix in a module they compute may add to a class
}

// blockKey is a block that instances of class on run.
type blockKey struct {
	n  *Node
	on *ns
}

func (u *unit) readCallbacks() {
	r := &callbacks{u: u, duties: map[*ns][]duty{}, made: map[*ns]map[string]*method{}, any: map[*ns]map[string]*method{}, blocks: map[blockKey]*method{},
		below: map[*ns][]*ns{}, own: map[string][]*method{}, custom: map[string]bool{}, mixed: map[*ns]bool{}, mixins: map[*ns][]duty{}}
	u.callbacks = r
	for _, c := range u.order {
		for _, k := range []*ns{c, c.meta} {
			for name, ms := range k.methods {
				r.own[name] = append(r.own[name], ms...)
			}
		}
	}
	var models []*ns
	for _, c := range u.order {
		if u.isModel(c) && len(c.bodies) > 0 && !u.abstract(c) {
			models = append(models, c)
		}
	}
	for _, c := range models {
		r.of(c)
	}
	r.computed(models)
	sigs := map[*ns]map[string]string{}
	for _, c := range models {
		sigs[c] = r.make(c)
		for _, a := range u.ancestors(c) {
			if a.ns != nil && a.ns != c && !a.ns.module {
				r.below[a.ns] = append(r.below[a.ns], c)
			}
		}
	}
	for _, c := range models {
		r.either(c, sigs)
	}
}

// of is what class c declares, after what the class above it does.
func (r *callbacks) of(c *ns) []duty {
	if ds, ok := r.duties[c]; ok {
		return ds
	}
	r.duties[c] = nil // a class that derives from itself
	var ds []duty
	if s, ok := r.u.superOf(c); ok && s.ns != nil {
		ds = slices.Clone(r.of(s.ns))
	}
	r.script(&ds).class(c)
	r.duties[c] = ds
	return ds
}

func (r *callbacks) script(ds *[]duty) *script {
	return &script{u: r.u, running: map[*Node]bool{}, below: declaresBelow, mixed: func(m *ns) { r.mixed[m] = true },
		call: func(n, from *Node, at grapeAt) bool { return r.call(ds, n, from, at) }}
}

// computed notes the models that the program mixes a module into that isn't known (ns.open). That it is one of the program's that no class
// mixes in by its name is taken for certain. So such a call may add a callback in the moments for which one of those declares any, and in no other.
func (r *callbacks) computed(models []*ns) {
	if !slices.ContainsFunc(models, func(c *ns) bool { return c.open }) {
		return
	}
	for _, c := range r.u.order {
		for _, a := range r.u.ancestors(c) {
			if !c.module && a.ns != nil && a.ns.module {
				r.mixed[a.ns] = true
			}
		}
	}
	var loose []duty
	for _, m := range r.u.order {
		if !m.module || r.mixed[m] {
			continue
		}
		sc := r.script(&loose)
		sc.mixed = nil
		for _, b := range append(r.u.includedBodies(m), r.u.prependedBodies(m)...) {
			sc.body(b.n, nil, grapeAt{c: m, f: b.f, s: scope{lex: b.lex, on: m}})
		}
	}
	var but []string // the moments, by what they begin with, in which none of those has a part
	for _, name := range momentNames {
		main, part := moments[name].runs[0][1], false
		for _, k := range []string{name, name + " validation"} {
			for _, at := range moments[k].runs {
				part = part || slices.ContainsFunc(loose, func(d duty) bool { return d.runs(at[0], at[1], moments[k].actions) })
			}
		}
		if !part && !strings.HasSuffix(name, " validation") {
			but = append(but, main)
		}
	}
	for _, c := range models {
		if n := c.opened; c.open && n != nil {
			var ds []duty
			r.gem(&ds, metaName(recordBase), n.Str("name")+" callbacks", but, duty{n: n, at: grapeAt{c: c, f: c.bodies[0].f}})
			r.mixins[c] = ds
		}
	}
}

// declaresBelow reports a call without a receiver below n that this file reads.
func declaresBelow(n *Node) bool {
	if n == nil {
		return false
	}
	if n.T == "CallNode" {
		if r := n.N("receiver"); r == nil || r.T == "SelfNode" {
			name := n.Str("name")
			if _, ok := callbackCalls[name]; ok || gemMacros[name] != nil || associationKinds[name] || strings.HasPrefix(name, "validate") ||
				name == "set_callback" || name == "skip_callback" {
				return true
			}
		}
	}
	return slices.ContainsFunc(children(n), declaresBelow)
}

// call reads call n of a class body; false: it is none that is read here.
func (r *callbacks) call(ds *[]duty, n, from *Node, at grapeAt) bool {
	name := n.Str("name")
	own := r.u.lookup(at.c.meta, name, 0, true).m != nil
	if own {
		return false // the program's own of that name
	}
	opts, _ := r.u.optionValues(n, at.s)
	base := duty{n: n, at: at, conds: condsOf(opts)}
	if v, given := opts["on"]; given {
		base.only, _ = v.texts() // of a validation: a context of the program's own, in which no save validates
	}
	args := written(n)
	switch {
	case callbackCalls[name].event != "":
		p := callbackCalls[name]
		base.phase, base.event = p.phase, p.event
		if p.only != nil {
			base.only = p.only
		}
		*ds = append(*ds, r.named(args, blockOf(n), name, base)...)
	case name == "set_callback" || name == "skip_callback":
		if len(args) < 2 {
			return true
		}
		event, ok := r.u.eval(args[0], at.s).str()
		phase, ok2 := r.u.eval(args[1], at.s).str()
		if !ok || !ok2 {
			return true
		}
		base.phase, base.event = phase, event
		given := r.named(args[2:], blockOf(n), phase+"_"+event, base)
		if name == "set_callback" {
			*ds = append(*ds, given...)
			return true
		}
		for _, g := range given {
			skip(ds, g)
		}
	case name == "validate":
		base.event = atValidate
		*ds = append(*ds, r.named(args, blockOf(n), name, base)...)
	case strings.HasPrefix(name, "validates"):
		base.event = atValidate
		r.checks(ds, name, args, opts, base)
	case associationKinds[name]:
		r.depends(ds, name, args, opts, base)
	case name == "define_model_callbacks":
		for _, a := range args {
			if s, ok := r.u.eval(a, at.s).str(); ok {
				for _, phase := range []string{"before_", "around_", "after_"} {
					r.custom[phase+s] = true
				}
			}
		}
	case gemMacros[name] != nil || from == n && r.unread(name):
		r.gem(ds, metaName(recordBase), name+" callbacks", gemMacros[name], base)
	default:
		return false
	}
	return true
}

// unread reports that name, called in a model's body, may be a class method of a gem that adds callbacks: none that is known not to, no
// operator, question or writer, and none of a method of the program (one that it adds to every class, say), unless that declares some.
func (r *callbacks) unread(name string) bool {
	if quietMacros[name] || r.custom[name] || name == "" || strings.ContainsAny(name[len(name)-1:], "=?<>+-*/%!~^&|]@`") {
		return false
	}
	own := r.own[name]
	return len(own) == 0 || slices.ContainsFunc(own, func(m *method) bool { return m.kind == mDef && declaresBelow(m.node.N("body")) })
}

// skip takes callback g out of ds, or where it states conditions lets it run only where they don't hold.
func skip(ds *[]duty, g duty) {
	for i := 0; i < len(*ds); i++ {
		d := &(*ds)[i]
		if d.phase != g.phase || d.event != g.event || d.key != g.key {
			continue
		}
		if len(g.conds) == 0 {
			*ds = slices.Delete(*ds, i, i+1)
			i--
			continue
		}
		d.conds = clip(d.conds)
		for _, c := range g.conds {
			c.not = !c.not
			d.conds = append(d.conds, c)
		}
	}
}

// named are the callbacks that the arguments args and block b of callback method name name.
func (r *callbacks) named(args []*Node, b *Node, name string, base duty) []duty {
	var out []duty
	add := func(key string, call func(k maker) *Node) {
		d := base
		d.key, d.call = key, call
		out = append(out, d)
	}
	block := func(b *Node) {
		m := r.block(b, name, base.at)
		add(place(b), func(k maker) *Node { return r.direct(k, m, k.node("SelfNode")) })
	}
	for i, a := range args {
		switch {
		case a.T == "LambdaNode":
			block(a)
			continue
		case a.T == "CallNode" && a.N("receiver") == nil && (a.Str("name") == "lambda" || a.Str("name") == "proc") && blockOf(a) != nil:
			block(blockOf(a))
			continue
		case a.T == "HashNode": // its options
			continue
		}
		if names, ok := r.u.eval(a, base.at.s).texts(); ok {
			for _, m := range names {
				add(m, func(k maker) *Node { return k.call(nil, m) })
				out[len(out)-1].method = m
			}
			continue
		}
		if readsLocal(a) { // of the method that declares it: what it is there can't be asked elsewhere
			if b == nil || i < len(args)-1 { // else its options, before the block
				add(place(a), func(k maker) *Node { return k.call(nil, "send", k.call(nil, name)) })
			}
			continue
		}
		// an object that answers by the callback's own name: its value is asked
		k, key := maker{a}, place(a)
		of := r.u.eval(a, base.at.s).cls
		if of != nil {
			key, of = "::"+of.qn, of.meta
		}
		m := r.block(k.block(k.body(r.on(k, of, a, name, k.node("SelfNode")))), name+" of an object", base.at)
		add(key, func(k maker) *Node { return r.direct(k, m) })
	}
	if b != nil {
		block(b)
	}
	return out
}

// readsLocal reports a read of a local variable in n.
func readsLocal(n *Node) bool {
	return n != nil && (n.T == "LocalVariableReadNode" || slices.ContainsFunc(children(n), readsLocal))
}

// place tells node n from the others of the program.
func place(n *Node) string { return fmt.Sprintf("@%p:%d", n.doc, n.S) }

// block is the method that instances of the class or concern block b is written in run it as.
func (r *callbacks) block(b *Node, name string, at grapeAt) *method {
	on := at.c
	if at.s.lex != nil && at.s.lex.ns != nil {
		in := at.s.lex.ns
		if o := r.u.nss[strings.TrimSuffix(in.qn, concernSide)]; o != nil {
			in = o
		}
		if slices.ContainsFunc(r.u.ancestors(at.c), func(a anc) bool { return a.ns == in }) {
			on = in
		}
	}
	k := blockKey{b, on}
	if m := r.blocks[k]; m != nil {
		return m
	}
	m := r.u.blockMethod(on, name, b, at.s.lex, at.f)
	r.blocks[k] = m
	if r.u.given[b] == nil {
		r.u.given[b] = m
	}
	return m
}

// checks reads a validates call: the checks of the program's own classes, and the query of a uniqueness.
func (r *callbacks) checks(ds *[]duty, name string, args []*Node, opts map[string]value, base duty) {
	add := func(word string, body func(k maker) []*Node) {
		k := maker{base.n}
		m := r.block(k.block(k.body(body(k)...)), word, base.at)
		d := base
		d.key, d.call = place(base.n)+word, func(k maker) *Node { return r.direct(k, m) }
		*ds = append(*ds, d)
	}
	var fields []string
	for _, a := range args {
		if s, ok := r.u.eval(a, base.at.s).str(); ok {
			fields = append(fields, s)
		}
	}
	unique := func(of value) {
		scope := []string{}
		for i, k := range of.keys {
			if s, _ := k.str(); s == "scope" {
				scope, _ = of.vals[i].texts()
			}
		}
		for _, f := range fields {
			add("uniqueness of "+f, func(k maker) []*Node {
				var pairs []*Node
				for _, c := range append([]string{f}, scope...) {
					pairs = append(pairs, k.node("AssocNode", nodeField("key", k.symbol(c)), nodeField("value", k.call(nil, c))))
				}
				return []*Node{k.call(k.constant(base.at.c.qn), "exists?", k.node("KeywordHashNode", listField("elements", pairs...)))}
			})
		}
	}
	switch name {
	case "validates_with":
		for _, a := range args {
			if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
				c := r.u.resolve(base.at.s.lex, a).ns
				add("validates_with "+a.Str("name"), func(k maker) []*Node {
					return []*Node{r.on(k, c, k.call(a, "new"), "validate", k.node("SelfNode"))}
				})
			}
		}
	case "validates_each":
		if b := blockOf(base.n); b != nil {
			*ds = append(*ds, r.named(nil, b, name, base)...)
		}
	case "validates_associated":
		for _, f := range fields {
			add("validates_associated "+f, func(k maker) []*Node { return []*Node{k.call(k.call(nil, f), "valid?")} })
		}
	case "validates_uniqueness_of":
		of := value{keys: []value{}}
		for _, k := range sortedNames(opts) {
			of.keys, of.vals = append(of.keys, text(k)), append(of.vals, opts[k])
		}
		unique(of)
	case "validates", "validates!":
		for _, o := range sortedNames(opts) {
			v := opts[o]
			switch {
			case builtInChecks[o] || v.truth && !v.is:
			case o == "uniqueness":
				unique(v)
			default:
				check := r.u.camelize(o) + "Validator"
				c := r.u.modelNamed(base.at.c, check)
				if c == nil {
					r.gem(ds, check, "validate_each", nil, duty{n: base.n, at: base.at, event: atValidate, only: base.only, conds: base.conds})
					continue
				}
				for _, f := range fields {
					add(check+" of "+f, func(k maker) []*Node {
						return []*Node{r.on(k, c, k.call(k.constant(c.qn), "new"), "validate_each", k.node("SelfNode"), k.symbol(f), k.call(nil, f))}
					})
				}
			}
		}
	}
}

// constant is the class or module of the program called qn.
func (k maker) constant(qn string) *Node {
	var n *Node
	for _, name := range strings.Split(qn, "::") {
		n = k.node("ConstantPathNode", nodeField("parent", n), field{name: "name", kind: fStr, str: name})
	}
	return n
}

// depends reads what association call name does to the other's rows as the record ends (dependent:), and to its time (touch:).
func (r *callbacks) depends(ds *[]duty, name string, args []*Node, opts map[string]value, base duty) {
	of, ok := r.u.first(args, base.at.s)
	if !ok {
		return
	}
	on := func(phase, event string, call func(k maker) *Node) {
		d := base
		d.phase, d.event, d.key, d.only, d.conds, d.call = phase, event, name+" "+of, nil, nil, call
		*ds = append(*ds, d)
	}
	if t, given := opts["touch"]; given && name == "belongs_to" && (!t.truth || t.is) {
		for _, event := range []string{atCreate, atUpdate, atDestroy, atTouch} {
			on("after", event, func(k maker) *Node { return k.call(k.call(nil, of), "touch") })
		}
	}
	how, given := opts["dependent"]
	if !given {
		return
	}
	many, phase := strings.HasSuffix(name, "many"), "before"
	if name == "belongs_to" {
		phase = "after"
	}
	word, _ := how.str()
	on(phase, atDestroy, func(k maker) *Node {
		it := k.call(nil, of)
		none := func() *Node {
			key := ""
			if a := r.u.records.assoc(base.at.c, of); a != nil {
				key = a.key
			}
			if key == "" {
				return k.call(nil, "attributes")
			}
			return k.node("KeywordHashNode", listField("elements", k.node("AssocNode", nodeField("key", k.symbol(key)), nodeField("value", k.node("NilNode")))))
		}
		switch {
		case strings.HasPrefix(word, "restrict_") && many:
			return k.call(it, "empty?")
		case strings.HasPrefix(word, "restrict_"):
			return it
		case word == "nullify" && many:
			return k.call(it, "update_all", none())
		case word == "nullify":
			return k.call(it, "update_columns", none())
		case strings.HasPrefix(word, "delete") && many:
			return k.call(it, "delete_all")
		case strings.HasPrefix(word, "delete"):
			return k.call(it, "delete")
		case many:
			return k.call(it, "destroy_all")
		}
		return k.call(it, "destroy")
	})
}

// gem adds the part that library method owner.name may have in any moment but those of but.
func (r *callbacks) gem(ds *[]duty, owner, name string, but []string, base duty) {
	base.key = owner + "." + name
	base.phase = strings.Join(but, " ")
	base.call = func(k maker) *Node {
		n := k.call(nil, name)
		w := r.u.webAt(n)
		w.unread = append(w.unread, [2]string{owner, name})
		return n
	}
	*ds = append(*ds, base)
}

// modules are the parts that the modules of libraries among c's ancestors may have.
func (r *callbacks) modules(c *ns) []duty {
	var out []duty
	at := grapeAt{c: c, f: c.bodies[0].f}
	seen := map[string]bool{}
	for _, a := range append(clip(r.u.ancestors(c)), r.u.ancestors(c.meta)...) {
		if a.ns != nil || seen[a.lib] || quietModule(a.lib) {
			continue
		}
		seen[a.lib] = true
		owner := a.lib
		if owner == "" {
			owner = "(a module that is computed)"
		}
		r.gem(&out, owner, "callbacks", nil, duty{n: c.bodies[0].n, at: at})
	}
	for _, a := range r.u.ancestors(c) {
		if a.ns != nil {
			out = append(out, r.mixins[a.ns]...)
		}
	}
	return out
}

// runs reports whether d is a part of moment name's phase and event.
func (d *duty) runs(phase, event string, actions []string) bool {
	return d.phase == phase && d.event == event &&
		(d.only == nil || slices.ContainsFunc(d.only, func(a string) bool { return slices.Contains(actions, a) }))
}

// make makes c's method for each moment that something runs in, and tells what each runs.
func (r *callbacks) make(c *ns) map[string]string {
	all := append(r.modules(c), r.of(c)...)
	made, sigs, same := map[string]*method{}, map[string]string{}, map[string]*method{}
	r.made[c] = made
	for _, name := range momentNames {
		m := moments[name]
		var ds []*duty
		for i := range all { // a gem's part, of which no order is known
			d := &all[i]
			main := m.runs[0][1]
			if d.event == atAny && !strings.HasSuffix(name, " validation") && !slices.Contains(strings.Fields(d.phase), main) {
				ds = append(ds, d)
			}
		}
		for _, at := range m.runs {
			for i := range all {
				if all[i].runs(at[0], at[1], m.actions) {
					ds = append(ds, &all[i])
				}
			}
		}
		var sig strings.Builder
		for _, d := range ds {
			fmt.Fprintf(&sig, "%s %s %s %s", d.phase, d.event, d.key, place(d.n))
			if m := r.fixed(c, d); m != nil { // of two classes with the same callbacks one may define the method again
				sig.WriteString(" " + m.owner.qn)
			}
			for _, x := range d.conds {
				if m := r.u.runs(c, x.name); m != nil {
					sig.WriteString(" " + m.owner.qn)
				}
			}
			sig.WriteByte('\n')
		}
		if sigs[name] = sig.String(); len(ds) == 0 {
			continue
		}
		if o := same[sig.String()]; o != nil {
			made[name] = o
			continue
		}
		made[name] = r.method(c, name+" callbacks", ds)
		same[sig.String()] = made[name]
	}
	return sigs
}

// method is the method of c called name that runs ds in turn.
func (r *callbacks) method(of *ns, name string, ds []*duty) *method {
	in := of.bodies[0]
	var body []*Node
	for _, d := range ds {
		k := maker{in.n}
		if d.n.doc == in.n.doc {
			k = maker{d.n}
		}
		var n *Node
		if m := r.fixed(of, d); m != nil {
			n = r.direct(k, m)
		} else {
			n = d.call(k)
		}
		for i := len(d.conds) - 1; i >= 0; i-- {
			c := d.conds[i]
			var p *Node
			switch {
			case c.name != "":
				if p = k.call(nil, c.name); r.u.runs(of, c.name) != nil {
					p = r.direct(k, r.u.runs(of, c.name))
				}
			case c.n != nil:
				at := d.at
				at.s.lex = c.lex
				p = r.direct(k, r.block(c.n, "callback condition", at))
			default: // not said
				p = k.call(nil, "send", k.call(nil, "condition"))
			}
			n = k.cond(p, n, c.not)
		}
		body = append(body, n)
	}
	k := maker{in.n}
	return r.u.blockMethod(of, name, k.block(k.body(body...)), in.lex, in.f)
}

// fixed is the method that callback d of a record of class c itself is (nil: which isn't fixed, or it is no method by its name). A class
// below c has a method of its own for the moment where this differs (either).
func (r *callbacks) fixed(c *ns, d *duty) *method {
	if d.method == "" {
		return nil
	}
	return r.u.runs(c, d.method)
}

// direct is a call of method m, and no other of its name, on self with args.
func (r *callbacks) direct(k maker, m *method, args ...*Node) *Node {
	n := k.call(nil, m.name, args...)
	w := r.u.webAt(n)
	w.runs = append(w.runs, m)
	return n
}

// on is a call of method name on recv, an object of class c itself (nil: not known) or the class c.meta is of.
func (r *callbacks) on(k maker, c *ns, recv *Node, name string, args ...*Node) *Node {
	n := k.call(recv, name, args...)
	if c != nil {
		if m := r.u.runs(c, name); m != nil {
			w := r.u.webAt(n)
			w.runs = append(w.runs, m)
		}
	}
	return n
}

// either makes, for each moment of c in which a class below c runs something else, the method that runs the one or the other: a
// record that is loaded by c, or that a method of c is called on, may be of any of them.
func (r *callbacks) either(c *ns, sigs map[*ns]map[string]string) {
	r.any[c] = r.made[c]
	if len(r.below[c]) == 0 {
		return
	}
	out, same := map[string]*method{}, map[string]*method{}
	r.any[c] = out
	in := c.bodies[0]
	k := maker{in.n}
	run := func(m *method) *Node { return r.direct(k, m) }
	for _, name := range momentNames {
		own := r.made[c][name]
		var body []*Node
		key := sigs[c][name]
		for _, b := range r.below[c] {
			if m := r.made[b][name]; m != nil && sigs[b][name] != sigs[c][name] {
				body = append(body, k.cond(k.call(nil, "instance_of?", k.constant(b.qn)), run(m), false))
				key += b.qn + "\n" + sigs[b][name]
			}
		}
		if len(body) == 0 {
			out[name] = own
			continue
		}
		if m := same[key]; m != nil {
			out[name] = m
			continue
		}
		if own != nil {
			body = append(body, run(own))
		}
		out[name] = r.u.blockMethod(c, name+" callbacks of any", k.block(k.body(body...)), in.lex, in.f)
		same[key] = out[name]
	}
}

// ran gives call e, method name of a record of class c (exact: of no class below it), written at n, what the library runs for it, in
// place of the note that this isn't known.
func (x *fn) ran(e *ctree.Expr, c *ns, name string, n *Node, exact bool) {
	of := x.u.callbacks.any[c]
	if exact {
		of = x.u.callbacks.made[c]
	}
	if of == nil {
		return
	}
	var kws []*ctree.Expr
	for _, k := range e.Keywords {
		if k.Keyword != runsUnknown {
			kws = append(kws, k)
		}
	}
	e.Keywords = kws
	for i, moment := range recordRuns[name] {
		if strings.HasSuffix(moment, " validation") && unvalidated(n) {
			continue
		}
		if m := of[moment]; m != nil {
			f := methodRef(e.Site, m)
			f.Keyword = runsKeywords[i]
			e.Keywords = append(e.Keywords, f)
		}
	}
}

// unvalidated reports validate: false among the arguments of call n.
func unvalidated(n *Node) bool {
	if n.T != "CallNode" && n.T != "SuperNode" { // super without parentheses passes on what it was given
		return false
	}
	for _, a := range callArgs(n) {
		if a.T == "KeywordHashNode" {
			for _, e := range a.L("elements") {
				if e.T == "AssocNode" && literalName(e.N("key")) == "validate" && e.N("value").T == "FalseNode" {
					return true
				}
			}
		}
	}
	return false
}

// runsNote is the argument by which call name of library class owner says that it runs the callbacks of a class that isn't known (nil: it
// runs none).
func runsNote(at ctree.Site, owner, name string) *ctree.Expr {
	if len(recordRuns[name]) == 0 || owner != recordBase && owner != metaName(recordBase) && owner != relationClass {
		return nil
	}
	return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("String"), Lit: model.LitString, Text: "a record of a class that isn't known here", Keyword: runsUnknown}
}
