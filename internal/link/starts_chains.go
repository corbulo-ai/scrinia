package link

import (
	"maps"
	"net"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/localchain"
	"github.com/corbulo-ai/scrinia/internal/localchain/published"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// The chains commands open and talk to (model.ChainCalls).

// startChain is one call of a tool that opens a chain or talks to one.
type startChain struct {
	at                           startPlace
	does                         model.ChainDoes
	address, number, fork, block string
	place                        model.ChainPlace
	accounts                     model.ChainAccounts
	opened                       *startChain
	gaps                         []chainGap

	inside  *startChain // of one that a container publishes: the one as its program opens it
	stopped *startPlace // of one it opens: a later command that may have ended it
	row     uint32      // its row of ChainCalls, once it has one
	written bool
	kept    string // of one that a container publishes at a port that is not known: which file sets it to a value the index does not hold (keptOf), "" for none
}

// chainGap is why fact of of a call is not known.
type chainGap struct {
	of model.ChainFact
	startGap
}

func (x *startChain) gap(of model.ChainFact, why model.Reason, read string) {
	if g := (chainGap{of, startGap{why, x.at, read}}); !slices.Contains(x.gaps, g) {
		x.gaps = append(x.gaps, g)
	}
}

// open is what is not known of fact of, "" where nothing is said to be.
func (x *startChain) open(of model.ChainFact) string {
	for _, g := range x.gaps {
		if g.of == of {
			return g.read
		}
	}
	return ""
}

// same reports calls that say the same at one place.
func (x *startChain) same(o *startChain) bool {
	return x.at == o.at && x.does == o.does && x.address == o.address && x.number == o.number && x.fork == o.fork && x.block == o.block &&
		x.place == o.place && x.accounts == o.accounts && x.opened == o.opened && slices.Equal(x.gaps, o.gaps)
}

// chain follows command c as a call of a tool that opens a chain or talks to one. alone says that this is all there is to follow of it.
func (r *scripter) chain(c *buildstep.Command, via []startPlace) (alone bool) {
	call, ok := catalog.ReadChain(r.rules, c.Words)
	if !ok || r.put(call.Tool, c.Dir) != nil {
		return false
	}
	outer := r.env
	r.env = envWith(r.env, c.Sets)
	defer func() { r.env = outer }()
	x := &startChain{at: r.place(via)}
	names := r.networks(&call, c.Dir)
	if call.Rule.Chain.Serves {
		r.opens(x, &call, names)
	} else {
		r.talks(x, &call, names)
	}
	r.met(x, c)
	if !call.Alone() {
		return false
	}
	if f := call.Rule.Chain; f.Config != nil {
		w, _ := call.Of([]string{f.Config.ConfigFlag})
		r.configuration(&catalog.Program{Name: call.Tool, TestFiles: &catalog.TestCall{Form: f.Config, Config: w}}, c.Dir, via, "what "+call.Tool+" runs")
		r.anything(via)
	}
	r.into(c, via)
	return true
}

// met adds call x, made by command c, unless one that says the same is there: a condition may put the same words on the line twice.
func (r *scripter) met(x *startChain, c *buildstep.Command) {
	if c.Perhaps && !c.Starts {
		x.gap(model.ChainFactCall, model.ReasonUnexpandedMacro, "whether this command runs: "+r.decides(c))
	}
	r.calls++
	if slices.ContainsFunc(r.chains, x.same) {
		return
	}
	r.chains = append(r.chains, x)
	if x.does == model.ChainDoesServes && (c.Beside || r.beside) { // else what comes after it waits until it has ended
		r.served = append(r.served, x)
	}
}

// either records that a condition decides which of the calls from the one at from on is made.
func (r *scripter) either(from int) {
	for _, x := range r.chains[from:] {
		x.gap(model.ChainFactCall, model.ReasonUnexpandedMacro, "whether the command has these words: a condition of the script decides it")
	}
}

// ends are the commands that end a program running beside others.
var ends = map[string]bool{"kill": true, "pkill": true, "killall": true, "fuser": true}

// stops records that a command at at may have ended the chains opened so far.
func (r *scripter) stops(at startPlace) {
	for _, s := range r.served {
		if s.stopped == nil {
			s.stopped = &at
		}
	}
}

// chainNames are what a tool's configuration says of the networks it names.
type chainNames struct {
	sets   map[string]string // nil where none was read
	known  bool              // what sets does not have, the configuration does not state
	doubts []startGap        // what ran before and may have written another
}

// say is setting name, for fact of of call x: read so, that fact is as doubtful as the file is.
func (n *chainNames) say(x *startChain, of model.ChainFact, name string) (string, bool) {
	if len(n.doubts) > 0 { // the first is enough: each command before it may have
		if g := (chainGap{of, n.doubts[0]}); !slices.Contains(x.gaps, g) {
			x.gaps = append(x.gaps, g)
		}
	}
	value, has := n.sets[name]
	return value, has
}

// networks are what the names of call's tool stand for, by the configuration a flag names, or the nearest at or above directory dir.
func (r *scripter) networks(call *catalog.ChainCall, dir string) *chainNames {
	f := call.Rule.Chain
	names := f.Files
	if f.Config != nil {
		names = f.Config.Config
		if w, is := call.Of([]string{f.Config.ConfigFlag}); is {
			file := shellline.Join(dir, w.Text)
			if !w.Exact || file == "" {
				return &chainNames{}
			}
			dir, names = path.Dir(file), []string{path.Base(file)}
		}
	}
	if len(names) == 0 {
		return &chainNames{known: true}
	}
	if dir == "" {
		return &chainNames{}
	}
	out := &chainNames{}
	for d := range upwards(dir) {
		for _, n := range names {
			w := r.find(path.Join(d, n), true)
			if w.none {
				continue
			}
			if out.doubts = w.doubts; w.found && w.file {
				out.sets = r.files.settings[w.source]
				_, out.known = out.sets[""]
			}
			return out
		}
		if d == checkoutRoot {
			break
		}
	}
	out.known = f.Config == nil && !r.built // hardhat has a configuration
	return out
}

// loneVariable is a text that is one variable of a shell.
var loneVariable = regexp.MustCompile(`^\$\{?(\w+)\}?$`)

// value is word w with the value of the variable it is, where a file gives it one.
func (r *scripter) value(w catalog.CommandWord) string {
	if m := loneVariable.FindStringSubmatch(w.Text); m != nil && !w.Exact && w.Text != unsaid {
		if v := r.env[m[1]]; v != "" && !shellline.Varies(v) {
			return v
		}
	}
	return w.Text
}

// withheldLogin is the login of an address of which a part is not stored.
var withheldLogin = regexp.MustCompile(`://[^/@]*` + withheld.Mark + `[^/@]*@`)

// stored is the address w holds as far as it is known, "" where what is not stored may be of its host.
func stored(w catalog.CommandWord) string {
	text, _, cut := strings.Cut(withheldLogin.ReplaceAllString(w.Stored, "://"), withheld.Mark)
	_, host, is := strings.Cut(text, "://")
	if cut && (!is || !strings.ContainsAny(host, "/?")) {
		return ""
	}
	return text
}

// shown is text, a number or a block of a chain, unless it has the form of a key.
func shown(text string) string {
	if withheld.Key(text) {
		return ""
	}
	return text
}

// deciding are the variables and the expressions of a text.
var deciding = regexp.MustCompile(`\$\{\{.*?\}\}|\$\{?\w+`)

// lacks says why text, a part of a call, is not known: by its variables alone, for what stands beside one, or for where it is not set, may
// be a key.
func lacks(what, text string) string {
	var names []string
	for _, n := range deciding.FindAllString(text, -1) {
		if shellline.HasExpression(n) {
			n = noTexts(n)
		} else {
			n = "$" + strings.Trim(n, "${")
		}
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 || strings.Contains(text, unsaid) {
		return what + ": a variable decides it"
	}
	return what + ": " + strings.Join(names, ", ") + " decides it, and no file read sets it"
}

// lacksOf is lacks, but that of a variable of text that a file sets to a value the index does not hold, the file is named (keptOf).
func lacksOf(what, text string, keptIn func(name string) string) string {
	if says := keptOf(text, keptIn); says != "" {
		return what + ": " + says
	}
	return lacks(what, text)
}

// keptOf says which file sets the first variable of text that one sets to a value the index does not hold, "" for none: keptIn has the file of a
// variable, "" for none.
func keptOf(text string, keptIn func(name string) string) string {
	if strings.Contains(text, unsaid) {
		return ""
	}
	for _, n := range deciding.FindAllString(text, -1) {
		if name := strings.Trim(n, "${"); !shellline.HasExpression(n) && keptIn(name) != "" {
			return "$" + name + " decides it, which " + keptIn(name) + " sets to a value the index does not hold"
		}
	}
	return ""
}

// lacks says why text, a part of a call, is not known.
func (r *scripter) lacks(what, text string) string {
	return lacksOf(what, text, func(name string) string { return r.keptIn(name, r.env[name]) })
}

// keptIn is the file that gives variable name, which has value v here, a value the index does not hold; "" for none.
func (r *scripter) keptIn(name, v string) string {
	if !shellline.Varies(v) {
		return ""
	}
	return r.kept[name]
}

// opens fills x with the chain that call opens.
func (r *scripter) opens(x *startChain, call *catalog.ChainCall, names *chainNames) {
	f := call.Rule.Chain
	x.does, x.place = model.ChainDoesServes, model.ChainPlaceOpened
	fact := func(of model.ChainFact, what string, flags []string, otherwise string) string {
		w, is := call.Of(flags)
		switch text := r.value(w); {
		case !is && call.Open:
			x.gap(of, model.ReasonUnexpandedMacro, what+": a word of the command that is not read may say it")
			return ""
		case !is:
			return otherwise
		case strings.Contains(text, unsaid):
			x.gap(of, model.ReasonUnexpandedMacro, r.lacks(what, text))
			return ""
		case strings.ContainsAny(text, "$`"):
			x.gap(of, model.ReasonUnexpandedMacro, r.lacks(what, text))
			return shown(text)
		default:
			return shown(text)
		}
	}
	host := f.Host
	if v := r.env[f.HostEnv]; f.HostEnv != "" && v != "" {
		host = v
	}
	if _, answers := call.Of([]string{f.HTTP}); f.HTTP != "" && !answers {
		x.gap(model.ChainFactAddress, model.ReasonConfiguration, "where it is served: without "+f.HTTP+" it answers at no address")
	} else {
		host, port := fact(model.ChainFactAddress, "the host it is served at", f.Hosts, host), fact(model.ChainFactAddress, "the port it is served at", f.Ports, f.Port)
		if host != "" && port != "" {
			x.address, _ = localchain.Address("http://" + net.JoinHostPort(host, port))
		}
	}
	r.copies(x, call, names)
	otherwise := f.Number
	if _, stated := call.Of(f.Numbers); f.Itself != "" && !stated && !call.Open {
		otherwise, _ = names.say(x, model.ChainFactNumber, f.Named+f.Itself+localchain.NetworkNumber)
	}
	copied := f.Copied && (x.fork != "" || x.open(model.ChainFactFork) != "")
	if copied {
		otherwise = ""
	}
	made, genesis := call.Of(f.Genesis)
	if genesis {
		otherwise = ""
	}
	if x.number = fact(model.ChainFactNumber, "the number", f.Numbers, otherwise); x.number == "" && x.open(model.ChainFactNumber) == "" {
		switch {
		case genesis:
			x.gap(model.ChainFactNumber, model.ReasonConfiguration, "the number: "+made.Text+" may state it")
		case copied:
			x.gap(model.ChainFactNumber, model.ReasonOutsideCode, "the number: it is that of the chain copied")
		default:
			x.gap(model.ChainFactNumber, model.ReasonConfiguration, "the number: the configuration computes it, or was not read")
		}
	}
	r.startsWith(x, call, names, genesis)
}

// copies fills x with the chain whose state the one call runs, or opens, starts with.
func (r *scripter) copies(x *startChain, call *catalog.ChainCall, names *chainNames) {
	f := call.Rule.Chain
	w, is := call.Of(f.Forks)
	if !is {
		setting := f.Named + f.Itself + localchain.NetworkFork
		var stated string
		var has bool
		if f.Itself != "" && !call.Open {
			stated, has = names.say(x, model.ChainFactFork, setting)
		}
		switch {
		case call.Open:
			x.gap(model.ChainFactFork, model.ReasonUnexpandedMacro, "whether it copies a chain: a word of the command that is not read may say it")
		case f.Itself == "":
		case names.sets == nil:
			x.gap(model.ChainFactFork, model.ReasonConfiguration, "whether it copies a chain: the configuration may say it, and was not read")
		case has && stated != "":
			x.fork = stated
			x.gap(model.ChainFactBlock, model.ReasonConfiguration, "the block copied: "+setting+" may state it")
		case has:
			x.gap(model.ChainFactFork, model.ReasonConfiguration, "the chain copied: "+setting+" of the configuration computes it")
		}
		return
	}
	text, block := localchain.Block(r.value(w))
	if w.Withheld {
		text, block = stored(w), ""
	}
	address, isAddress := localchain.Address(text)
	switch {
	case strings.Contains(text, unsaid) && (!isAddress || address == unsaid):
		x.gap(model.ChainFactFork, model.ReasonUnexpandedMacro, r.lacks("the chain copied", text))
	case isAddress:
		x.fork = address
	case w.Exact && nameForm.MatchString(text):
		x.fork = text
		if at, _ := names.say(x, model.ChainFactFork, f.Named+text+localchain.NetworkAddress); at != "" && f.Files != nil {
			x.fork = at
		} else {
			x.gap(model.ChainFactFork, model.ReasonConfiguration, "the address "+text+" stands for")
		}
	default:
		x.gap(model.ChainFactFork, model.ReasonConfiguration, "the chain copied: its address is not read")
	}
	at, stated := call.Of(f.Blocks)
	switch text := r.value(at); {
	case !stated && block == "" && call.Open:
		x.gap(model.ChainFactBlock, model.ReasonUnexpandedMacro, "the block copied: a word of the command that is not read may say it")
	case !stated:
		x.block = shown(block)
	case strings.Contains(text, unsaid):
		x.gap(model.ChainFactBlock, model.ReasonUnexpandedMacro, r.lacks("the block copied", text))
	case strings.ContainsAny(text, "$`"):
		x.block = shown(text)
		x.gap(model.ChainFactBlock, model.ReasonUnexpandedMacro, r.lacks("the block copied", text))
	default:
		x.block = shown(text)
	}
	if x.block == "" && (stated || block != "") && x.open(model.ChainFactBlock) == "" {
		x.gap(model.ChainFactBlock, model.ReasonNotBuilt, "the block copied: it has the form of a key, and is not stored")
	}
}

// nameForm is a name a configuration gives a network, or the chain a tool knows by it.
var nameForm = regexp.MustCompile(`^[A-Za-z][\w-]{0,40}$`)

// startsWith fills x with whose the accounts are that the chain call opens starts with.
func (r *scripter) startsWith(x *startChain, call *catalog.ChainCall, names *chainNames, genesis bool) {
	f := call.Rule.Chain
	phrase, given := call.Of(f.Phrases)
	_, random := call.Of(f.Random)
	_, known := call.Of(f.PublishedBy)
	of := func(why model.Reason, read string) {
		x.gap(model.ChainFactAccounts, why, "the accounts it starts with: "+read)
	}
	switch {
	case given:
		r.keys(x, phrase, "the accounts it starts with")
	case random:
		x.accounts = model.AccountsPrivate
	case call.Open:
		of(model.ReasonUnexpandedMacro, "a word of the command that is not read may say them")
	case genesis:
		of(model.ReasonConfiguration, "the state it is given may have others")
	case f.Itself != "":
		r.configured(x, names, f.Named+f.Itself, "the accounts it starts with")
	case f.Published || known:
		x.accounts = model.AccountsPublished
	default:
		x.accounts = model.AccountsPrivate
	}
}

// configured fills x with the accounts the configuration gives network, by the word stored of them.
func (r *scripter) configured(x *startChain, names *chainNames, network, what string) {
	word, _ := names.say(x, model.ChainFactAccounts, network+localchain.NetworkAccounts)
	switch word {
	case localchain.WordPublished:
		x.accounts = model.AccountsPublished
	case localchain.WordRepository:
		x.accounts = model.AccountsRepository
	case localchain.WordMixed:
		x.gap(model.ChainFactAccounts, model.ReasonConfiguration, what+": some of the configuration's are published ones, and what runs takes one of them")
	case localchain.WordNode:
		r.nodes(x, what)
	default:
		x.gap(model.ChainFactAccounts, model.ReasonConfiguration, what+": the configuration computes them, or was not read")
	}
}

// nodes has x sign with the accounts the chain it talks to holds itself.
func (r *scripter) nodes(x *startChain, what string) {
	if x.opened != nil && x.opened.accounts != model.AccountsInvalid {
		x.accounts = x.opened.accounts
		return
	}
	x.gap(model.ChainFactAccounts, model.ReasonOutsideCode, what+": the chain it talks to signs with its own")
}

// secretForm is an expression of a workflow that is a secret of whoever runs it.
var secretForm = regexp.MustCompile(`^\$\{\{\s*secrets\.\w+\s*\}\}$`)

// keys fills x with whose the key or the phrase w is, or the keys, a comma between them.
func (r *scripter) keys(x *startChain, w catalog.CommandWord, what string) {
	text := r.value(w)
	of := func(why model.Reason, read string) { x.gap(model.ChainFactAccounts, why, what+": "+read) }
	if w.Withheld {
		text = w.Stored
	}
	switch {
	case secretForm.MatchString(text):
		x.accounts = model.AccountsPrivate
	case !w.Withheld && strings.ContainsAny(text, "$`"):
		x.gap(model.ChainFactAccounts, model.ReasonUnexpandedMacro, r.lacks(what, text))
	default:
		known, all := 0, strings.Split(text, ",")
		for _, k := range all {
			switch {
			case k == withheld.Published || published.Known(k):
				known++
			case k == withheld.Unpublished:
			case strings.Contains(k, withheld.Mark):
				of(model.ReasonNotBuilt, "the file holds what the command gives, which is not stored, and it is not written as a key alone")
				return
			case !withheld.Key(k):
				of(model.ReasonConfiguration, "what the command gives is no key and no phrase")
				return
			}
		}
		switch known {
		case len(all):
			x.accounts = model.AccountsPublished
		case 0:
			x.accounts = model.AccountsRepository
		default:
			of(model.ReasonConfiguration, "some of the keys are published ones")
		}
	}
}

// talks fills x with the chain that call talks to, and with whose keys.
func (r *scripter) talks(x *startChain, call *catalog.ChainCall, names *chainNames) {
	f := call.Rule.Chain
	switch sends, sure := call.Sends(); {
	case !sure:
		x.does = model.ChainDoesUnknown
		x.gap(model.ChainFactDoes, model.ReasonUnexpandedMacro, "whether it sends: a word of the command that is not read may say it")
	case sends:
		x.does = model.ChainDoesSends
	default:
		x.does = model.ChainDoesHolds
	}
	name, within := r.chosen(x, call, names)
	switch {
	case within:
		x.place, x.number = model.ChainPlaceInProcess, f.Number
		if f.Itself != "" {
			name = f.Itself
			if x.number, _ = names.say(x, model.ChainFactNumber, f.Named+name+localchain.NetworkNumber); x.number == "" {
				x.gap(model.ChainFactNumber, model.ReasonConfiguration, "the number: the configuration computes it, or was not read")
			}
			r.copies(x, call, names)
		}
	case x.address != "":
		r.reaches(x)
	default:
		x.gap(model.ChainFactPlace, model.ReasonConfiguration, "where the chain is: its address is not known")
	}
	if name != "" && x.number == "" {
		x.number, _ = names.say(x, model.ChainFactNumber, f.Named+name+localchain.NetworkNumber)
	}
	if x.does != model.ChainDoesHolds {
		r.signs(x, call, names, name)
	}
}

// chosen fills x with the address of the chain call names, or what decides it where it names none. name is the configuration's for
// it, "" where it has none; within says that the tool runs one within itself.
func (r *scripter) chosen(x *startChain, call *catalog.ChainCall, names *chainNames) (name string, within bool) {
	f, of := call.Rule.Chain, model.ChainFactAddress
	w, given := call.Of(call.Rule.Network.Flags)
	text := r.value(w)
	if w.Withheld { // the key of a provider, as often as not
		if x.address, _ = localchain.Address(stored(w)); x.address == "" {
			x.gap(of, model.ReasonNotBuilt, "the network: the script holds its address with a key, which is not stored")
		}
		return "", false
	}
	if !given {
		for _, s := range call.Rule.Network.Settings { // the first of them that is a variable set here
			if v := r.env[s]; v != "" {
				text, given = v, true
				break
			}
		}
	}
	if !given {
		stated, has := names.say(x, model.ChainFactPlace, f.Chosen)
		switch {
		case call.Open:
			x.gap(of, model.ReasonUnexpandedMacro, "the network: a word of the command that is not read may name it")
			return "", false
		case has && stated != "":
			text = stated
		case has || !names.known:
			x.gap(of, model.ReasonConfiguration, "the network: the command names none, and "+f.Chosen+" of the configuration was not read")
			return "", false
		case f.Else != "":
			text = f.Else
		default:
			return "", f.Within
		}
	}
	if f.Itself != "" && text == f.Itself {
		return "", true
	}
	address, is := localchain.Address(text)
	switch {
	case strings.Contains(text, unsaid) && (!is || address == unsaid):
		x.gap(of, model.ReasonUnexpandedMacro, r.lacks("the network", text))
	case is:
		x.address = address
	case nameForm.MatchString(text):
		if x.address, _ = names.say(x, of, f.Named+text+localchain.NetworkAddress); x.address == "" {
			x.address = text
			x.gap(of, model.ReasonConfiguration, "the address of "+text+": the configuration computes it, does not have it, or was not read")
		}
		return text, false
	default:
		x.gap(of, model.ReasonConfiguration, "the network: its address is not read")
	}
	return "", false
}

// reaches fills x with where the chain at its address is, and with the call before it that opened it.
func (r *scripter) reaches(x *startChain) {
	of := model.ChainFactPlace
	reach := localchain.ReachOf(x.address)
	var maybe *startChain
	for _, s := range r.served {
		if s.address == "" {
			if reach != localchain.Outside {
				maybe = s
			}
			continue
		}
		same, known := localchain.Same(x.address, s.address)
		if !known {
			maybe = s
		}
		if !same {
			continue
		}
		x.opened, x.place, x.number = s, model.ChainPlaceOpened, s.number
		if why := s.open(model.ChainFactCall); why != "" {
			x.gaps = append(x.gaps, chainGap{of, startGap{model.ReasonUnexpandedMacro, s.at, "whether the chain was opened: " + strings.TrimPrefix(why, "whether this command runs: ")}})
		}
		if s.stopped != nil {
			x.gaps = append(x.gaps, chainGap{of, startGap{model.ReasonUnexpandedMacro, *s.stopped, "whether the chain is still there: this command ends a program"}})
		}
		return
	}
	named := r.serviceAt(x.address)
	switch host := x.address; {
	case maybe != nil:
		why := "a variable decides its address, or the one talked to"
		if maybe.kept != "" {
			why = maybe.kept
		}
		x.gaps = append(x.gaps, chainGap{of, startGap{model.ReasonUnexpandedMacro, maybe.at, "whether it is the chain opened here: " + why}})
	case reach == localchain.Outside:
		x.place = model.ChainPlaceOutside
	case reach == localchain.Machine:
		x.place = model.ChainPlaceThisMachine
	case shellline.Varies(host):
		x.gap(of, model.ReasonUnexpandedMacro, r.lacks("where the chain is", host))
	case named != "":
		x.gap(of, model.ReasonNotBuilt, "where the chain is: "+named+": what a name leads to in a network that containers share is not followed")
	default:
		x.gap(of, model.ReasonConfiguration, "where the chain is: "+host+" is a name, or an address, of a network no file read states")
	}
}

// signs fills x with whose keys call signs with.
func (r *scripter) signs(x *startChain, call *catalog.ChainCall, names *chainNames, name string) {
	const what = "whose keys it signs with"
	f := call.Rule.Chain
	of := func(why model.Reason, read string) { x.gap(model.ChainFactAccounts, why, what+": "+read) }
	key, given := call.Of(f.Keys)
	kept, held := call.Of(f.Kept)
	_, stored := call.Of(f.Stores)
	_, asks := call.Of(f.Asks)
	_, unlocked := call.Of(f.Unlock)
	switch {
	case f.Config != nil && name == "" && x.address != "":
		of(model.ReasonConfiguration, "the configuration's for the network, which is not known")
	case f.Config != nil && name == "" && x.place != model.ChainPlaceInProcess:
		of(model.ReasonConfiguration, "the network is not known")
	case f.Config != nil:
		r.configured(x, names, f.Named+name, what)
	case given:
		r.keys(x, key, what)
	case stored:
		of(model.ReasonConfiguration, "those of the key store "+noTexts(kept.Text))
	case held, asks:
		x.accounts = model.AccountsPrivate
	case unlocked:
		r.nodes(x, what)
	case call.Open:
		of(model.ReasonUnexpandedMacro, "a word of the command that is not read may say it")
	case call.Rule.Contracts != nil:
		of(model.ReasonConfiguration, "the command gives none, and the script may take one itself")
	default:
		of(model.ReasonConfiguration, "the command gives none, and a variable of the tool may")
	}
}

// startHome is a chain a command made in a directory, for a program that then starts it.
type startHome struct{ program, home, number string }

// node follows command c as one of a program that runs a node (catalog.ReadNode). No name of a program says it is one, but that the same
// program made a chain in the directory it is started with.
func (r *scripter) node(c *buildstep.Command, via []startPlace) {
	call, ok := catalog.ReadNode(c.Words)
	if !ok {
		return
	}
	home := r.value(call.Home)
	if strings.Contains(home, unsaid) {
		return // two of them need not be one directory
	}
	if !call.Opens {
		r.homes = append(r.homes, startHome{call.Program, home, r.value(call.Number)})
		return
	}
	i := slices.IndexFunc(r.homes, func(h startHome) bool { return h.program == call.Program && h.home == home })
	if i < 0 {
		return
	}
	x := &startChain{at: r.place(via), does: model.ChainDoesServes, place: model.ChainPlaceOpened, number: r.homes[i].number}
	if shellline.Varies(x.number) {
		x.gap(model.ChainFactNumber, model.ReasonUnexpandedMacro, r.lacks("the number", x.number))
		if strings.Contains(x.number, unsaid) {
			x.number = ""
		}
	}
	if at := r.value(call.Address); at != "" && !strings.Contains(at, unsaid) {
		x.address, _ = localchain.Address("http://" + at)
	}
	if x.address == "" {
		x.gap(model.ChainFactAddress, model.ReasonConfiguration, "where it is served: the files below its home decide it")
	}
	x.gap(model.ChainFactAccounts, model.ReasonConfiguration, "the accounts it starts with: those the commands before gave its genesis")
	r.met(x, c)
}

// elsewhere are the chains that service sc opens and talks to, whose image no file builds: only the words it states itself say what it runs.
func (x *starter) elsewhere(sc *startScope) []*startChain {
	if len(sc.entry.words) == 0 { // the image's own program gets the command
		return nil
	}
	env := map[string]string{}
	maps.Copy(env, sc.env)
	r := &scripter{files: x.files, tree: x.tree, built: true, rules: x.rules, at: sc.entry.words[0].at, in: map[string]bool{}, env: env}
	r.look = func(p string, _ bool) startWay {
		return startWay{gap: startGap{model.ReasonConfiguration, sc.at, "what the image holds at " + p}}
	}
	r.command(&buildstep.Command{Words: append(wordsOf(sc.entry), wordsOf(sc.command)...), Dir: sc.runsIn()}, nil)
	return r.chains
}

// addChains adds to r the calls cs, of the program at row scope of the file named by p, or of the command at that row of r's commands,
// where p is NoStr.
func (x *starter) addChains(r *model.StartRecord, in *model.Interner, p model.StrIx, scope uint32, cs []*startChain) {
	t, g := &r.Chains, &r.ChainOpen
	str := func(text string) model.StrIx {
		if text == "" {
			return model.NoStr
		}
		return in.Intern(text)
	}
	for _, c := range cs {
		c.row, c.written = uint32(len(t.Path)), true
		t.Path, t.Scope, t.At, t.Line = append(t.Path, p), append(t.Scope, scope), append(t.At, in.Intern(c.at.path)), append(t.Line, c.at.line)
		t.Does, t.Address, t.Chain = append(t.Does, c.does), append(t.Address, str(c.address)), append(t.Chain, str(c.number))
		t.Fork, t.Block, t.Opened = append(t.Fork, str(c.fork)), append(t.Block, str(c.block)), append(t.Opened, model.NoIndex)
		t.Place, t.Accounts = append(t.Place, c.place), append(t.Accounts, c.accounts)
		for _, w := range c.gaps {
			g.Call, g.Of, g.Reason = append(g.Call, c.row), append(g.Of, w.of), append(g.Reason, w.why)
			g.At, g.Line, g.Read = append(g.At, in.Intern(w.at.path)), append(g.Line, w.at.line), append(g.Read, in.Intern(w.read))
		}
	}
	x.chains = append(x.chains, cs...)
}

// opened puts into r which call opened the chain each talks to: once every one has its row, for a line that another command needs is
// followed for it first, and has its rows with its own.
func (x *starter) opened(r *model.StartRecord, in *model.Interner) {
	at := map[startPlace][]*startChain{}
	for _, c := range x.chains {
		if c.does == model.ChainDoesServes {
			at[c.at] = append(at[c.at], c)
		}
	}
	for _, c := range x.chains {
		by := c.opened
		if by == nil {
			continue
		}
		if by.inside != nil {
			by = by.inside
		}
		if !by.written {
			if i := slices.IndexFunc(at[by.at], func(o *startChain) bool { return o.address == by.address }); i >= 0 {
				by = at[by.at][i]
			}
		}
		if by.written {
			r.Chains.Opened[c.row] = by.row
			continue
		}
		g := &r.ChainOpen
		g.Call, g.Of, g.Reason = append(g.Call, c.row), append(g.Of, model.ChainFactPlace), append(g.Reason, model.ReasonConfiguration)
		g.At, g.Line, g.Read = append(g.At, in.Intern(by.at.path)), append(g.Line, by.at.line), append(g.Read, in.Intern("which call opened it: the one here is of no command of its own"))
	}
}
