// Declarations of github.com/spf13/cobra at v1.10.2 (declarations only, no body).

package cobra

import (
	p1 "bytes"
	p4 "context"
	p2 "github.com/spf13/pflag"
	p3 "io"
	p0 "text/template"
	p5 "time"
)

func AddTemplateFunc(name string, tmplFunc interface{})
func AddTemplateFuncs(tmplFuncs p0.FuncMap)
func AppendActiveHelp(compArray []Completion, activeHelpStr string) []Completion
func ArbitraryArgs(cmd *Command, args []string) error

const BashCompCustom = "cobra_annotation_bash_completion_custom"
const BashCompFilenameExt = "cobra_annotation_bash_completion_filename_extensions"
const BashCompOneRequiredFlag = "cobra_annotation_bash_completion_one_required_flag"
const BashCompSubdirsInDir = "cobra_annotation_bash_completion_subdirs_in_dir"

func CheckErr(msg interface{})

type Command struct {
	Use                      string
	Aliases                  []string
	SuggestFor               []string
	Short                    string
	GroupID                  string
	Long                     string
	Example                  string
	ValidArgs                []Completion
	ValidArgsFunction        CompletionFunc
	Args                     PositionalArgs
	ArgAliases               []string
	BashCompletionFunction   string
	Deprecated               string
	Annotations              map[string]string
	Version                  string
	PersistentPreRun         func(cmd *Command, args []string)
	PersistentPreRunE        func(cmd *Command, args []string) error
	PreRun                   func(cmd *Command, args []string)
	PreRunE                  func(cmd *Command, args []string) error
	Run                      func(cmd *Command, args []string)
	RunE                     func(cmd *Command, args []string) error
	PostRun                  func(cmd *Command, args []string)
	PostRunE                 func(cmd *Command, args []string) error
	PersistentPostRun        func(cmd *Command, args []string)
	PersistentPostRunE       func(cmd *Command, args []string) error
	commandgroups            []*Group
	args                     []string
	flagErrorBuf             *p1.Buffer
	flags                    *p2.FlagSet
	pflags                   *p2.FlagSet
	lflags                   *p2.FlagSet
	iflags                   *p2.FlagSet
	parentsPflags            *p2.FlagSet
	globNormFunc             func(f *p2.FlagSet, name string) p2.NormalizedName
	usageFunc                func(*Command) error
	usageTemplate            *tmplFunc
	flagErrorFunc            func(*Command, error) error
	helpTemplate             *tmplFunc
	helpFunc                 func(*Command, []string)
	helpCommand              *Command
	helpCommandGroupID       string
	completionCommandGroupID string
	versionTemplate          *tmplFunc
	errPrefix                string
	inReader                 p3.Reader
	outWriter                p3.Writer
	errWriter                p3.Writer
	FParseErrWhitelist       FParseErrWhitelist
	CompletionOptions        CompletionOptions
	commandsAreSorted        bool
	commandCalledAs          struct {
		name   string
		called bool
	}
	ctx                        p4.Context
	commands                   []*Command
	parent                     *Command
	commandsMaxUseLen          int
	commandsMaxCommandPathLen  int
	commandsMaxNameLen         int
	TraverseChildren           bool
	Hidden                     bool
	SilenceErrors              bool
	SilenceUsage               bool
	DisableFlagParsing         bool
	DisableAutoGenTag          bool
	DisableFlagsInUseLine      bool
	DisableSuggestions         bool
	SuggestionsMinimumDistance int
}

func (*Command) GenBashCompletion(w p3.Writer) error
func (*Command) GenBashCompletionFile(filename string) error
func (*Command) genBashCompletion(w p3.Writer, includeDesc bool) error
func (*Command) GenBashCompletionFileV2(filename string, includeDesc bool) error
func (*Command) GenBashCompletionV2(w p3.Writer, includeDesc bool) error
func (*Command) Context() p4.Context
func (*Command) SetContext(ctx p4.Context)
func (*Command) SetArgs(a []string)
func (*Command) SetOutput(output p3.Writer)
func (*Command) SetOut(newOut p3.Writer)
func (*Command) SetErr(newErr p3.Writer)
func (*Command) SetIn(newIn p3.Reader)
func (*Command) SetUsageFunc(f func(*Command) error)
func (*Command) SetUsageTemplate(s string)
func (*Command) SetFlagErrorFunc(f func(*Command, error) error)
func (*Command) SetHelpFunc(f func(*Command, []string))
func (*Command) SetHelpCommand(cmd *Command)
func (*Command) SetHelpCommandGroupID(groupID string)
func (*Command) SetCompletionCommandGroupID(groupID string)
func (*Command) SetHelpTemplate(s string)
func (*Command) SetVersionTemplate(s string)
func (*Command) SetErrPrefix(s string)
func (*Command) SetGlobalNormalizationFunc(n func(f *p2.FlagSet, name string) p2.NormalizedName)
func (*Command) OutOrStdout() p3.Writer
func (*Command) OutOrStderr() p3.Writer
func (*Command) ErrOrStderr() p3.Writer
func (*Command) InOrStdin() p3.Reader
func (*Command) getOut(def p3.Writer) p3.Writer
func (*Command) getErr(def p3.Writer) p3.Writer
func (*Command) getIn(def p3.Reader) p3.Reader
func (*Command) UsageFunc() (f func(*Command) error)
func (*Command) getUsageTemplateFunc() func(w p3.Writer, data interface{}) error
func (*Command) Usage() error
func (*Command) HelpFunc() func(*Command, []string)
func (*Command) getHelpTemplateFunc() func(w p3.Writer, data interface{}) error
func (*Command) Help() error
func (*Command) UsageString() string
func (*Command) FlagErrorFunc() (f func(*Command, error) error)
func (*Command) UsagePadding() int
func (*Command) CommandPathPadding() int
func (*Command) NamePadding() int
func (*Command) UsageTemplate() string
func (*Command) HelpTemplate() string
func (*Command) VersionTemplate() string
func (*Command) getVersionTemplateFunc() func(w p3.Writer, data interface{}) error
func (*Command) ErrPrefix() string
func (*Command) argsMinusFirstX(args []string, x string) []string
func (*Command) Find(args []string) (*Command, []string, error)
func (*Command) findSuggestions(arg string) string
func (*Command) findNext(next string) *Command
func (*Command) Traverse(args []string) (*Command, []string, error)
func (*Command) SuggestionsFor(typedName string) []string
func (*Command) VisitParents(fn func(*Command))
func (*Command) Root() *Command
func (*Command) ArgsLenAtDash() int
func (*Command) execute(a []string) (err error)
func (*Command) preRun()
func (*Command) postRun()
func (*Command) ExecuteContext(ctx p4.Context) error
func (*Command) Execute() error
func (*Command) ExecuteContextC(ctx p4.Context) (*Command, error)
func (*Command) ExecuteC() (cmd *Command, err error)
func (*Command) ValidateArgs(args []string) error
func (*Command) ValidateRequiredFlags() error
func (*Command) checkCommandGroups()
func (*Command) InitDefaultHelpFlag()
func (*Command) InitDefaultVersionFlag()
func (*Command) InitDefaultHelpCmd()
func (*Command) ResetCommands()
func (*Command) Commands() []*Command
func (*Command) AddCommand(cmds ...*Command)
func (*Command) Groups() []*Group
func (*Command) AllChildCommandsHaveGroup() bool
func (*Command) ContainsGroup(groupID string) bool
func (*Command) AddGroup(groups ...*Group)
func (*Command) RemoveCommand(cmds ...*Command)
func (*Command) Print(i ...interface{})
func (*Command) Println(i ...interface{})
func (*Command) Printf(format string, i ...interface{})
func (*Command) PrintErr(i ...interface{})
func (*Command) PrintErrln(i ...interface{})
func (*Command) PrintErrf(format string, i ...interface{})
func (*Command) CommandPath() string
func (*Command) DisplayName() string
func (*Command) UseLine() string
func (*Command) DebugFlags()
func (*Command) Name() string
func (*Command) HasAlias(s string) bool
func (*Command) CalledAs() string
func (*Command) hasNameOrAliasPrefix(prefix string) bool
func (*Command) NameAndAliases() string
func (*Command) HasExample() bool
func (*Command) Runnable() bool
func (*Command) HasSubCommands() bool
func (*Command) IsAvailableCommand() bool
func (*Command) IsAdditionalHelpTopicCommand() bool
func (*Command) HasHelpSubCommands() bool
func (*Command) HasAvailableSubCommands() bool
func (*Command) HasParent() bool
func (*Command) GlobalNormalizationFunc() func(f *p2.FlagSet, name string) p2.NormalizedName
func (*Command) Flags() *p2.FlagSet
func (*Command) LocalNonPersistentFlags() *p2.FlagSet
func (*Command) LocalFlags() *p2.FlagSet
func (*Command) InheritedFlags() *p2.FlagSet
func (*Command) NonInheritedFlags() *p2.FlagSet
func (*Command) PersistentFlags() *p2.FlagSet
func (*Command) ResetFlags()
func (*Command) HasFlags() bool
func (*Command) HasPersistentFlags() bool
func (*Command) HasLocalFlags() bool
func (*Command) HasInheritedFlags() bool
func (*Command) HasAvailableFlags() bool
func (*Command) HasAvailablePersistentFlags() bool
func (*Command) HasAvailableLocalFlags() bool
func (*Command) HasAvailableInheritedFlags() bool
func (*Command) Flag(name string) (flag *p2.Flag)
func (*Command) persistentFlag(name string) (flag *p2.Flag)
func (*Command) ParseFlags(args []string) error
func (*Command) Parent() *Command
func (*Command) mergePersistentFlags()
func (*Command) updateParentsPflags()
func (*Command) RegisterFlagCompletionFunc(flagName string, f CompletionFunc) error
func (*Command) GetFlagCompletionFunc(flagName string) (CompletionFunc, bool)
func (*Command) initCompleteCmd(args []string)
func (*Command) getCompletions(args []string) (*Command, []Completion, ShellCompDirective, error)
func (*Command) InitDefaultCompletionCmd(args ...string)
func (*Command) GenFishCompletion(w p3.Writer, includeDesc bool) error
func (*Command) GenFishCompletionFile(filename string, includeDesc bool) error
func (*Command) MarkFlagsRequiredTogether(flagNames ...string)
func (*Command) MarkFlagsOneRequired(flagNames ...string)
func (*Command) MarkFlagsMutuallyExclusive(flagNames ...string)
func (*Command) ValidateFlagGroups() error
func (*Command) enforceFlagGroupsForCompletion()
func (*Command) genPowerShellCompletion(w p3.Writer, includeDesc bool) error
func (*Command) genPowerShellCompletionFile(filename string, includeDesc bool) error
func (*Command) GenPowerShellCompletionFile(filename string) error
func (*Command) GenPowerShellCompletion(w p3.Writer) error
func (*Command) GenPowerShellCompletionFileWithDesc(filename string) error
func (*Command) GenPowerShellCompletionWithDesc(w p3.Writer) error
func (*Command) MarkFlagRequired(name string) error
func (*Command) MarkPersistentFlagRequired(name string) error
func (*Command) MarkFlagFilename(name string, extensions ...string) error
func (*Command) MarkFlagCustom(name string, f string) error
func (*Command) MarkPersistentFlagFilename(name string, extensions ...string) error
func (*Command) MarkFlagDirname(name string) error
func (*Command) MarkPersistentFlagDirname(name string) error
func (*Command) GenZshCompletionFile(filename string) error
func (*Command) GenZshCompletion(w p3.Writer) error
func (*Command) GenZshCompletionFileNoDesc(filename string) error
func (*Command) GenZshCompletionNoDesc(w p3.Writer) error
func (*Command) MarkZshCompPositionalArgumentFile(argPosition int, patterns ...string) error
func (*Command) MarkZshCompPositionalArgumentWords(argPosition int, words ...string) error
func (*Command) genZshCompletionFile(filename string, includeDesc bool) error
func (*Command) genZshCompletion(w p3.Writer, includeDesc bool) error

const CommandDisplayNameAnnotation = "cobra_annotation_command_display_name"

func CompDebug(msg string, printToStdErr bool)
func CompDebugln(msg string, printToStdErr bool)
func CompError(msg string)
func CompErrorln(msg string)

type Completion = string
type CompletionFunc = func(cmd *Command, args []string, toComplete string) ([]Completion, ShellCompDirective)
type CompletionOptions struct {
	DisableDefaultCmd         bool
	DisableNoDescFlag         bool
	DisableDescriptions       bool
	HiddenDefaultCmd          bool
	DefaultShellCompDirective *ShellCompDirective
}

func (*CompletionOptions) SetDefaultShellCompDirective(directive ShellCompDirective)
func CompletionWithDesc(choice string, description string) Completion

var EnableCaseInsensitive bool
var EnableCommandSorting bool
var EnablePrefixMatching bool
var EnableTraverseRunHooks bool

func Eq(a interface{}, b interface{}) bool
func ExactArgs(n int) PositionalArgs
func ExactValidArgs(n int) PositionalArgs

type FParseErrWhitelist struct{ UnknownFlags bool }

func FixedCompletions(choices []Completion, directive ShellCompDirective) CompletionFunc

const FlagSetByCobraAnnotation = "cobra_annotation_flag_set_by_cobra"

func GetActiveHelpConfig(cmd *Command) string

type Group struct {
	ID    string
	Title string
}

func Gt(a interface{}, b interface{}) bool
func MarkFlagCustom(flags *p2.FlagSet, name string, f string) error
func MarkFlagDirname(flags *p2.FlagSet, name string) error
func MarkFlagFilename(flags *p2.FlagSet, name string, extensions ...string) error
func MarkFlagRequired(flags *p2.FlagSet, name string) error
func MatchAll(pargs ...PositionalArgs) PositionalArgs
func MaximumNArgs(n int) PositionalArgs
func MinimumNArgs(n int) PositionalArgs

var MousetrapDisplayDuration p5.Duration
var MousetrapHelpText string

func NoArgs(cmd *Command, args []string) error
func NoFileCompletions(cmd *Command, args []string, toComplete string) ([]Completion, ShellCompDirective)
func OnFinalize(y ...func())
func OnInitialize(y ...func())
func OnlyValidArgs(cmd *Command, args []string) error

type PositionalArgs func(cmd *Command, args []string) error

func RangeArgs(min int, max int) PositionalArgs

type ShellCompDirective int

func (ShellCompDirective) string() string

const ShellCompDirectiveDefault ShellCompDirective = 0
const ShellCompDirectiveError ShellCompDirective = 1
const ShellCompDirectiveFilterDirs ShellCompDirective = 16
const ShellCompDirectiveFilterFileExt ShellCompDirective = 8
const ShellCompDirectiveKeepOrder ShellCompDirective = 32
const ShellCompDirectiveNoFileComp ShellCompDirective = 4
const ShellCompDirectiveNoSpace ShellCompDirective = 2
const ShellCompNoDescRequestCmd = "__completeNoDesc"
const ShellCompRequestCmd = "__complete"

type SliceValue interface{ GetSlice() []string }

func WriteStringAndCheck(b p3.StringWriter, s string)

type tmplFunc struct {
	tmpl string
	fn   func(p3.Writer, interface{}) error
}
