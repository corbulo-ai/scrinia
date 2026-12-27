package model

import "fmt"

// KeyRole is what a data file's line says of the key it names. It is not called an
// entry's role: "entry" is the framework entry vocabulary (EntryKind).
type KeyRole uint8

// Key roles.
const (
	KeyInvalid    KeyRole = iota // zero value; never stored
	KeySets                      // the key is set to the value: KEY=value, a compose environment map member
	KeyPasses                    // the key is passed from the outer environment, with no value (compose environment list member KEY)
	KeyNames                     // the key is listed with no value (turbo globalEnv, a workflow's env read list)
	KeyDocuments                 // an assignment in an example file or in a comment: documented, never set
	KeyMentions                  // the key's spelling occurs in a file whose format has no structural reader (basis name heuristic)
	KeyImportsAll                // every key of another object or file: Refs names it (k8s envFrom, compose env_file)
	KeyData                      // a key of a data document with no tool meaning (a configuration file's db.host)

	// How the program of the entry's scope is run (OfRun): the entry names no cell; its value is the property's.
	KeyRunKind       // what runs it: a kind the tool names (Deployment, DaemonSet, CronJob)
	KeyRunImage      // the container image it runs in
	KeyRunBuild      // the directory its image is built from
	KeyRunBuildFile  // the build file its image is built by
	KeyRunBuildStage // the stage of the build file its image is
	KeyRunDirectory  // the directory it starts in
	KeyRunUser       // the user it runs as
	KeyRunEntrypoint // the program started, before the words of KeyRunCommand
	KeyRunCommand    // the command, or the words after the entrypoint
	KeyRunCopies     // how many copies run at the same time
	KeyRunCopiesMin  // the fewest copies something that changes their number keeps
	KeyRunCopiesMax  // the most copies something that changes their number starts
	KeyRunRestart    // when it is started again after it ends
	KeyRunAttempts   // how often a run that failed is tried again
	KeyRunSchedule   // when it is started: a cron expression, or, where Key is a setting of a host's timer (OnCalendar, OnBootSec), what that setting takes
	KeyRunOverlap    // what happens to a run that is due while the one before still runs
	KeyRunReplace    // how a new version takes the place of the one running: whether both run at once
	KeyRunTimeLimit  // how long a run may take before it is ended, in the unit the tool states
	KeyRunStopTime   // how long it is given to end after it is told to, before it is killed
	KeyRunStopSignal // the signal that tells it to end
	KeyRunReady      // the check that says it can take work
	KeyRunAlive      // the check that says it still works: it is started again when the check fails
	KeyRunAfter      // another part of the deployment it is started after: Key names that part, the value what is waited for
	KeyRunPort       // a port it is reached at
	KeyRunMemory     // the most memory it may take before it is killed
	KeyRunMount      // a path of the container where something from outside the image takes the place of what the image holds

	// How the files of a build stage come to be (OfBuild): Key is the path made, the value what it is made from. The
	// entry names no cell. A key with a dollar is no path the file says; a value that is Open is not known, the path
	// made all the same.
	KeyMakes   // a command makes the file Key from the source the value names, a path of the stage; a Key ending in a slash: files in that directory. With a ref (CellFile) it puts that file itself there: at Key, or in it where it is a directory
	KeyMayMake // a command that may write the file Key: it runs or not, or what it writes is not known (a Key with a dollar: any file). Its value is Open; None for one that makes the file only where there is none
	KeyBrings  // an instruction puts the path the value names at Key: a path of the build directory, or, with a ref (CellImage), of the stage or image it names. A Key ending in a slash is a directory. Refs of CellFile are the paths below the source it leaves out

)

// More of how the files of a build come to be: what a makefile states, as written, its variables not replaced (OfMake), and
// a step that runs a target of one (OfBuild).
const (
	KeyRunsTarget KeyRole = iota + KeyBrings + 1 // a command runs targets in the directory Key: Lit is the makefile named ("" for the one looked for), Refs the words given in order, targets and NAME=value (CellMake), and the variables set for the command (CellEnv, NAME=value; a dollar for a value not known). With words of CellCommand it is another tool that runs something else (a package's script, a compiler), run in the directory Key: the words are the command's own, one with a dollar not exactly known. An Open value: a shell decides whether it runs
	KeyTarget                                    // a rule of the target Key, its scope's; a value (Open) is the condition it stands below
	KeyNeeds                                     // the scope's target needs the target Key first
	KeyRecipe                                    // the scope's target runs the line the value is, Open below a condition; of a script, the command the value is
)

// More of how the program of the entry's scope is run (OfRun).
const (
	KeyRunRestartWait  KeyRole = iota + KeyRecipe + 1 // how long after it ended it is started again
	KeyRunStartsMax                                   // how often it is started within KeyRunStartsWindow: after that it is not started again
	KeyRunStartsWindow                                // the time in which the starts of KeyRunStartsMax are counted
	KeyRunLimit                                       // a limit of what it may take, past which what it asks for fails, or it is ended: Key is the setting, which names what of (LimitNOFILE: open files)
)

// What a tool's record says of contracts put on a chain (OfDeployed), as it was when the record was written: never what
// the chain holds now. An entry of the chain's scope, or of the scope of the contract made (DataScopeDeployed).
const (
	KeyDeployedScript      KeyRole = iota + KeyRunLimit + 1 // the script whose run the record is: the value its file's name, Key the directory of the project it is a script of ("." for the checkout's root)
	KeyDeployedUnread                                       // the file holds a record the rules could not read: the value says why
	KeyDeployedCommit                                       // the source commit the record names
	KeyDeployedTime                                         // when the record was last written, in seconds or milliseconds since 1970 as the tool writes it
	KeyDeployedListed                                       // where the record lists the contract, Key, and what it calls it there, the value (empty for nothing)
	KeyDeployedArgument                                     // an argument of the constructor: Key its position from 0, the value as the tool writes it
	KeyDeployedSender                                       // the account that sent the transaction
	KeyDeployedTransaction                                  // the hash of the transaction
	KeyDeployedOutcome                                      // whether the transaction was carried out: 1 a receipt says so, 0 it was reverted, empty the record has no receipt of it. No entry: the tool keeps no receipts
	// These name the account they are of (CellAccount, OfAccount).
	KeyDeployedAddress        // a contract was made at the account
	KeyDeployedOwner          // an event says the account's owner became the value. Of this role and those below, Path is the transaction, the event's index and, of a grant, the role: tx/index/role
	KeyDeployedAdmin          // an event says the admin of the proxy at the account became the value
	KeyDeployedImplementation // an event says the proxy at the account runs the code of the value
	KeyDeployedGrant          // an event says the value was given a role of the account
	KeyDeployedRevoke         // an event says a role of the account was taken from the value
)

// Key roles of a run that a workflow of steps states (OfRun, as those above).
const (
	KeyRunEvent     KeyRole = iota + KeyDeployedRevoke + 1 // an event that starts it: Key is the event (push), the value one filter of it, the filter's name first (branches: main); no value: the event with no filter stated. Of an event's filters of one name, one has to match; of those of different names, all
	KeyRunCondition                                        // what has to hold for it to run, an expression as written. ValueLiteral false: it is written never to run; any other is Open: the index does not decide it
	KeyRunShell                                            // the shell its command is given to
	KeyRunUses                                             // what it runs in place of a command of its own, as written: an action, a workflow, by a directory of the checkout or by a repository and a version of it
	KeyRunInput                                            // what it hands to that: Key is the path of the input (with.node-version, secrets.KEY)
	KeyRunRight                                            // a right its own token has on the service it runs on: Key what for (permissions.id-token), the value how far (write). Those of an inner part take the place of all of an outer one's; the value {} is none at all
	KeyRunApproval                                         // the environment it runs in, a name of the service, which keeps who has to approve such a run and which secrets it gets: neither is in the file
	KeyRunVaries                                           // it runs once for each combination of such values: Key is the path of one (matrix.os[0]); below include and exclude, a row of values added to the combinations or taken from them
)

// Key roles of a run that a compose file states (OfRun, as those above).
const (
	KeyRunProfile KeyRole = iota + KeyRunVaries + 1 // it is started only where the profile the value names is asked for, or it itself is by its name
	KeyRunName                                      // the name its container is given
	KeyRunFrom                                      // another file, or another part of one, that more of what is stated of it is taken from: of a file's scope, of all its parts
)

// OfMake reports whether the role is a makefile's own.
func (v KeyRole) OfMake() bool { return v >= KeyTarget && v <= KeyRecipe }

// OfRun reports whether the role says how a program is run: an entry of it is a property of its scope.
func (v KeyRole) OfRun() bool {
	return v >= KeyRunKind && v <= KeyRunMount || v >= KeyRunRestartWait && v <= KeyRunLimit || v >= KeyRunEvent && v <= KeyRunFrom
}

// OfBuild reports whether the role says how a file of a build stage comes to be.
func (v KeyRole) OfBuild() bool { return v >= KeyMakes && v <= KeyRunsTarget }

// OfDeployed reports whether the role is what a record says of contracts put on a chain.
func (v KeyRole) OfDeployed() bool { return v >= KeyDeployedScript && v <= KeyDeployedRevoke }

// OfAccount reports whether the role is what a record says of an account of a chain, which it names.
func (v KeyRole) OfAccount() bool { return v >= KeyDeployedAddress && v <= KeyDeployedRevoke }

// DataValue is what an entry's value is.
type DataValue uint8

// Data values.
const (
	ValueInvalid      DataValue = iota // zero value; never stored
	ValueLiteral                       // the value is the literal Lit, exactly
	ValueRef                           // the whole value is one reference: Refs holds it ($X, ${X})
	ValueInterpolated                  // text with references: Lit is the text, Refs the references; the value is Open (ReasonUnexpandedMacro)
	ValueNone                          // no value (KeyPasses, KeyNames, KeyMentions, KeyImportsAll)
	ValueOpen                          // an expression the format does not evaluate: Open (ReasonUnexpandedMacro); Lit is its text
	ValueWithheld                      // the file states a value its document kind does not have stored: that it is stated is, and the names it refers to (Refs), its text never
	ValueDefault                       // the file states none: Lit is the value the tool documents for that (a role OfRun only)
)

// ScopeKind is the part of a deployment a data file's entries apply to.
type ScopeKind uint8

// Scope kinds.
const (
	DataScopeInvalid   ScopeKind = iota // zero value; never stored
	DataScopeFile                       // the whole file
	DataScopeDocument                   // one document of a multi-document file
	DataScopeService                    // a compose service
	DataScopeContainer                  // a Kubernetes pod container (init containers separate)
	DataScopeStage                      // a Dockerfile stage
	DataScopeJob                        // a CI job or step
	DataScopeObject                     // a named deployment object: a ConfigMap, a Secret, a chart's values
	DataScopeSupply                     // a bundle of files supplied from outside the checkout
	DataScopeTarget                     // a rule of a makefile for one target: Name is the target as written
	DataScopeChain                      // a chain contracts are put on: its name is the chain's id
	DataScopeDeployed                   // one contract a record says was put on the enclosing chain: its name is the contract's, as recorded
	DataScopeProcess                    // a process type of a Procfile: it runs in the directory of its file, in no image the file names
	DataScopeAction                     // a step of an action the repository holds: it runs as a part of each step of a workflow that uses the action
	DataScopeScript                     // the commands of a shell script: Name is the shell its first line names with the options it gives it (sh -e), "" where it names none
)

// ScopeFlags are properties of a scope.
type ScopeFlags uint8

// Scope flags.
const (
	ScopeLast    ScopeFlags = 1 << iota // a Dockerfile stage that is the image's last
	ScopeChanges                        // the file changes a part of its name another file declares (a drop-in of a service, the timer that starts it): it is none itself
	ScopeExample                        // the file's own scope: the file is an example of one that is provided elsewhere (.env.example), and sets nothing
)

// CellKind is the kind of an outside thing where writes and reads of one name meet (the external cell). The entry that names it is a row of DataEntries: the cell has no table of its own.
type CellKind uint8

// Cell kinds.
const (
	CellInvalid   CellKind = iota // zero value: the entry writes no cell
	CellEnv                       // an environment variable of a process
	CellFlag                      // a command-line flag
	CellBuildArg                  // a container build argument
	CellObjectKey                 // a key of a named deployment object (a ConfigMap or Secret key, a chart value): Name is object/key
	CellFile                      // a file named by its path: the object an import of a whole file names
	CellImage                     // a container image, or a stage of the build file naming it
	CellMake                      // a variable of a makefile, or a word given to make
	CellAccount                   // an account of a chain: Name is chain id/address, the address in lower case
	CellCommand                   // a word of a command that runs something else (KeyRunsTarget), as written
)

// DataEntries are the keys a data file states: one row per key, in file order. A row of a cell
// kind is a write of (Cell, Key) (or, for KeyDocuments, KeyNames, KeyMentions, a statement about it) in its scope.
type DataEntries struct {
	Scope     []uint32      // row of DataScopes
	Path      []StrIx       // the key path as written, segments joined by the format's separator
	Key       []StrIx       // the key the tool sees (MODE); for KeyImportsAll NoStr
	Role      []KeyRole     // what the line says of the key
	Cell      []CellKind    // the cell the key names; CellInvalid for KeyData
	Value     []DataValue   // what the value is
	Lit       []LitIx       // ValueLiteral, ValueInterpolated, ValueOpen: the text; NoLit otherwise
	Refs      []Span        // ValueRef, ValueInterpolated, KeyImportsAll, ValueWithheld where the text names others: rows of DataRefs; empty otherwise
	Site      []Site        // the line
	Framework []FrameworkID // the catalogue package of the document-kind rule that gave the key its role; 0 for KeyData
	Rule      []uint32      // that rule's number in its package
}

// DataRefs are what an entry's value or import refers to: a cell by name, in a scope.
type DataRefs struct {
	Cell  []CellKind // the cell kind referred to
	Name  []StrIx    // its name
	Scope []uint32   // row of DataScopes it is resolved in
}

// DataScopes are the parts of a deployment a data file's entries apply to; row 0 is the file.
type DataScopes struct {
	Kind   []ScopeKind  // what part of the deployment it is
	Parent []uint32     `none:"index"` // the enclosing scope; NoIndex for the file
	Name   []StrIx      // its name (a service, a container, a stage); NoStr when it has none
	Flags  []ScopeFlags // its properties
	Site   []Site       // where it is written
}

// DataEntrySpec is the builder input for one DataEntries row.
type DataEntrySpec struct {
	Scope uint32        // row of DataScopes
	Path  StrIx         // the key path as written
	Key   StrIx         // the key the tool sees; NoStr for none
	Role  KeyRole       // what the line says of the key
	Cell  CellKind      // the cell the key names
	Value DataValue     // what the value is
	Lit   LitIx         // its text, or NoLit
	Refs  []DataRefSpec // what it refers to
	Site  Site          // the line
	Rule  RuleRef       // the document-kind rule
}

// DataRefSpec is the builder input for one DataRefs row.
type DataRefSpec struct {
	Cell  CellKind // the cell kind referred to
	Name  StrIx    // its name
	Scope uint32   // the scope it is resolved in
}

// AddScope appends a scope and returns its row.
func (b *FileBuilder) AddScope(kind ScopeKind, parent uint32, name string, flags ScopeFlags, site Site) uint32 {
	s := &b.f.Scopes
	ix := uint32(len(s.Kind))
	n := NoStr
	if name != "" {
		n = b.String(name)
	}
	s.Kind, s.Parent, s.Name, s.Flags, s.Site = append(s.Kind, kind), append(s.Parent, parent), append(s.Name, n), append(s.Flags, flags), append(s.Site, site)
	return ix
}

// AddDataEntry appends an entry and its refs.
func (b *FileBuilder) AddDataEntry(e DataEntrySpec) {
	r := &b.f.DataRefs
	span := Span{Off: uint32(len(r.Cell)), N: uint32(len(e.Refs))}
	for _, ref := range e.Refs {
		r.Cell, r.Name, r.Scope = append(r.Cell, ref.Cell), append(r.Name, ref.Name), append(r.Scope, ref.Scope)
	}
	d := &b.f.Data
	d.Scope, d.Path, d.Key, d.Role = append(d.Scope, e.Scope), append(d.Path, e.Path), append(d.Key, e.Key), append(d.Role, e.Role)
	d.Cell, d.Value, d.Lit, d.Refs = append(d.Cell, e.Cell), append(d.Value, e.Value), append(d.Lit, e.Lit), append(d.Refs, span)
	d.Site, d.Framework, d.Rule = append(d.Site, e.Site), append(d.Framework, e.Rule.Framework), append(d.Rule, e.Rule.Rule)
}

// data checks the data tables: columns, enums, indices, and the value and role shapes.
func (c *checker) data(f *FileFragment, ns int) {
	s, r, d := &f.Scopes, &f.DataRefs, &f.Data
	if !c.table("DataScopes", s) || !c.table("DataRefs", r) || !c.table("DataEntries", d) {
		return
	}
	for i := range s.Kind {
		w := fmt.Sprintf("scope %d", i)
		c.enum(w, s.Kind[i])
		c.enum(w, s.Flags[i])
		c.str(w, s.Name[i], ns, true)
		if (i == 0) != (s.Parent[i] == NoIndex) || (i > 0 && s.Parent[i] >= uint32(i)) {
			c.failf("%s: parent %d (the file scope is row 0, every other names an earlier row)", w, s.Parent[i])
		}
	}
	if len(d.Scope) > 0 && (len(s.Kind) == 0 || s.Kind[0] != DataScopeFile) {
		c.failf("data entries without the file scope in row 0")
	}
	for i := range r.Cell {
		w := fmt.Sprintf("data ref %d", i)
		c.enum(w, r.Cell[i])
		c.str(w, r.Name[i], ns, false)
		c.optIndex(w+" scope", r.Scope[i], len(s.Kind))
	}
	for i := range d.Role {
		w := fmt.Sprintf("data entry %d", i)
		c.enum(w, d.Role[i])
		c.enum(w, d.Value[i])
		if d.Cell[i] != CellInvalid {
			c.enum(w, d.Cell[i])
		}
		c.str(w, d.Path[i], ns, false)
		c.str(w, d.Key[i], ns, true)
		if int(d.Scope[i]) >= len(s.Kind) {
			c.failf("%s: scope %d outside %d", w, d.Scope[i], len(s.Kind))
		}
		c.optIndex(w+" lit", uint32(d.Lit[i]), len(f.Lits.Kind))
		if end := uint64(d.Refs[i].Off) + uint64(d.Refs[i].N); end > uint64(len(r.Cell)) {
			c.failf("%s: refs %v outside %d", w, d.Refs[i], len(r.Cell))
		}
		hasLit, hasRefs := d.Lit[i] != NoLit, d.Refs[i].N > 0
		switch v := d.Value[i]; {
		case v == ValueLiteral && (!hasLit || hasRefs && d.Role[i] != KeyBrings && d.Role[i] != KeyRunsTarget && d.Role[i] != KeyMakes), v == ValueDefault && (!hasLit || hasRefs || !d.Role[i].OfRun()), v == ValueRef && (hasLit || d.Refs[i].N != 1),
			v == ValueInterpolated && (!hasLit || !hasRefs), v == ValueOpen && !hasLit,
			v == ValueWithheld && hasLit, v == ValueNone && hasLit, v == ValueNone && hasRefs != (d.Role[i] == KeyImportsAll):
			c.failf("%s: value %v with lit %v and %d refs", w, v, hasLit, d.Refs[i].N)
		}
		if (d.Key[i] == NoStr) != (d.Role[i] == KeyImportsAll) {
			c.failf("%s: role %v with key %d (only an import of all keys names none)", w, d.Role[i], d.Key[i])
		}
		if (d.Cell[i] == CellInvalid) != (d.Role[i] == KeyData || d.Role[i] == KeyImportsAll || d.Role[i].OfRun() || d.Role[i].OfBuild() || d.Role[i].OfMake() || d.Role[i].OfDeployed() && !d.Role[i].OfAccount()) {
			c.failf("%s: role %v with cell %v (a data key, an import, a property of a run, a step of a build, a line of a makefile and what a record says of no account name no cell; every other role names one)", w, d.Role[i], d.Cell[i])
		}
	}
}
