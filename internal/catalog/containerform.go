package catalog

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ContainerForm is a tool that builds images, starts containers and runs commands in them: the flags that may stand before
// its subcommand, and its subcommands.
type ContainerForm struct {
	Flags    map[string]ContainerFlag
	Tasks    []ContainerTask
	Services *ServiceFiles // of a tool whose operands are services of files; nil for one whose operands are images
	Builds   []string      // the build file where a call names none, in the directory it builds: the first there is
	Store    string        // where it keeps its images, "" for docker's own: a tool finds there what another of the same store built
	Local    string        // what an image built here has before its name, which may be left out
}

// ContainerTask is a subcommand. One that is not listed is not read.
type ContainerTask struct {
	Words []string            // the subcommand's own
	Does  model.ContainerDoes // ContainerDoesInvalid: it builds and starts nothing
	Ends  bool                // it ends containers
	Names bool                // it gives the image of its first operand the name of its second too
	One   bool                // the first operand is the image, the service or the container, the words after it the command: no flag of the tool stands behind it
	Flags map[string]ContainerFlag
	Of    *ContainerForm // the subcommand is a tool of its own
}

// ServiceFiles are the files a tool of services reads, and what decides them.
type ServiceFiles struct {
	Names, Overrides []string // those looked for where none is given, in the directory it runs in and then above it: the first there is, and of the second list one laid over it
	Older            []string // Names in the order of the tool's version 1, where the tool may be that; it takes no two of Overrides
	Variables        string   // the file beside the first that gives values to the variables the files name
	Files, Profiles  string   // the variables of the environment that name the files, by ":", and the profiles, by ","
}

// Settings gives do the variables of the environment that decide what files of services f reads, or takes of them.
func (f *ContainerForm) Settings(do func(name string)) {
	if f.Services != nil {
		do(f.Services.Files)
		do(f.Services.Profiles)
	}
	for i := range f.Tasks {
		if f.Tasks[i].Of != nil {
			f.Tasks[i].Of.Settings(do)
		}
	}
}

// ContainerFlag is what a flag of such a tool says.
type ContainerFlag uint8

// What a flag says. A flag that no rule lists may take the next word, or not: what follows it is not read.
const (
	ContainerFlagInvalid    ContainerFlag = iota
	ContainerFlagAlone                    // nothing kept here, and it takes no value
	ContainerFlagValue                    // nothing kept here, and it takes one
	ContainerFlagDetached                 // the call does not wait for the container; it takes no value
	ContainerFlagNoNeeds                  // the services needed are not started; it takes no value
	ContainerFlagFile                     // the build file, or a file of services
	ContainerFlagProject                  // the directory paths of the files of services are read from
	ContainerFlagVariables                // the file in place of ServiceFiles.Variables
	ContainerFlagProfile                  // a profile whose services are taken
	ContainerFlagTag                      // a name of the image built
	ContainerFlagStage                    // the stage built
	ContainerFlagArgument                 // an argument of the build
	ContainerFlagSets                     // a variable: NAME=value, or a name alone for the caller's own
	ContainerFlagSetsFile                 // a file of variables
	ContainerFlagMount                    // a mount, source:target:options
	ContainerFlagMountParts               // a mount, by name=value and commas
	ContainerFlagEmpty                    // a directory that is empty at the start
	ContainerFlagDirectory                // the directory the command runs in
	ContainerFlagEntrypoint               // what takes the entrypoint's place
	ContainerFlagName                     // the container's name
	ContainerFlagPort                     // a port published, [address:]port of the machine:port of the container
	ContainerFlagNetwork                  // the network it is put in
)

// alone reports a flag that takes no value.
func (f ContainerFlag) alone() bool {
	return f == ContainerFlagAlone || f == ContainerFlagDetached || f == ContainerFlagNoNeeds
}

// ContainerCall is a call of such a tool.
type ContainerCall struct {
	Tool     string         // as written
	Form     *ContainerForm // the one its subcommand is of
	Task     *ContainerTask // nil where the subcommand is not read
	Operands []CommandWord
	// Unread is the word from which on nothing is read: a flag no rule lists, or a variable that may be one or several words.
	// "" where all is.
	Unread string
	given  []containerGiven
}

type containerGiven struct {
	flag ContainerFlag
	word CommandWord
}

// All are the values given by flag, in order.
func (c *ContainerCall) All(flag ContainerFlag) []CommandWord {
	var out []CommandWord
	for _, g := range c.given {
		if g.flag == flag {
			out = append(out, g.word)
		}
	}
	return out
}

// Tells reports a call that builds an image, or starts or enters a container, or of which that is not known.
func (c *ContainerCall) Tells() bool {
	return c.Task == nil || !c.Task.Names && c.Task.Does != model.ContainerDoesInvalid
}

// Last is the value given last by flag.
func (c *ContainerCall) Last(flag ContainerFlag) (w CommandWord, is bool) {
	if all := c.All(flag); len(all) > 0 {
		return all[len(all)-1], true
	}
	return w, false
}

// ReadContainer reads words as a call of the first of rules that is of such a tool and has its name.
func ReadContainer(rules []CommandRule, words []CommandWord) (c ContainerCall, ok bool) {
	if len(words) == 0 || !words[0].Exact {
		return c, false
	}
	i := slices.IndexFunc(rules, func(r CommandRule) bool { return r.Container != nil && r.Words[0] == path.Base(words[0].Text) })
	if i < 0 {
		return c, false
	}
	c = ContainerCall{Tool: words[0].Text, Form: rules[i].Container}
	rest := words[1:]
	for {
		if rest = c.read(rest, c.Form.Flags, true); c.Unread != "" || len(rest) == 0 {
			return c, true
		}
		t := slices.IndexFunc(c.Form.Tasks, func(t ContainerTask) bool {
			return len(rest) >= len(t.Words) && slices.EqualFunc(t.Words, rest[:len(t.Words)], func(a string, w CommandWord) bool { return w.Exact && a == w.Text })
		})
		if t < 0 {
			c.Unread = rest[0].Text
			return c, true
		}
		task := &c.Form.Tasks[t]
		rest = rest[len(task.Words):]
		if task.Of != nil {
			c.Form = task.Of
			continue
		}
		c.Task = task
		if task.Does == model.ContainerDoesInvalid && !task.Names {
			return c, true
		}
		if task.One {
			c.Operands = c.read(rest, task.Flags, true)
			return c, true
		}
		for len(rest) > 0 && c.Unread == "" {
			if rest = c.read(rest, task.Flags, false); c.Unread == "" && len(rest) > 0 {
				c.Operands, rest = append(c.Operands, rest[0]), rest[1:]
			}
		}
		return c, true
	}
}

// read takes the flags words begins with, and returns the words from the first that is none on. leads says that what a word means depends on
// those before it: one that is a variable, and may be none or several, is then not read, unless it is the last.
func (c *ContainerCall) read(words []CommandWord, flags map[string]ContainerFlag, leads bool) []CommandWord {
	for len(words) > 0 {
		w := words[0]
		if w.Text == "" || w.Text[0] != '-' || w.Text == "-" {
			if leads && !w.Exact && !w.One && w.Text != "" && w.Text[0] == '$' && len(words) > 1 {
				c.Unread = w.Text
				return nil
			}
			return words
		}
		words = words[1:]
		if w.Text == "--" {
			return words
		}
		takes, ok := c.flag(w, flags)
		switch {
		case !ok || takes != ContainerFlagInvalid && len(words) == 0:
			c.Unread = w.Text
			return nil
		case takes != ContainerFlagInvalid:
			c.given = append(c.given, containerGiven{takes, words[0]})
			words = words[1:]
		}
	}
	return nil
}

// flag reads one word that holds a flag, or several of one letter. takes is the flag whose value is the next word.
func (c *ContainerCall) flag(w CommandWord, flags map[string]ContainerFlag) (takes ContainerFlag, ok bool) {
	if strings.HasPrefix(w.Text, "--") {
		name, value, joined := strings.Cut(w.Text, "=")
		f, listed := flags[name]
		switch {
		case !listed:
			return takes, false
		case joined && f.alone():
			if value != "true" {
				return takes, value == "false" // and then it is as if it were not there
			}
			c.given = append(c.given, containerGiven{flag: f})
		case joined:
			c.given = append(c.given, containerGiven{f, CommandWord{Text: value, Exact: w.Exact, One: w.One, Withheld: w.Withheld}})
		case f.alone():
			c.given = append(c.given, containerGiven{flag: f})
		default:
			return f, true
		}
		return takes, true
	}
	for i := 1; i < len(w.Text); i++ {
		f, listed := flags["-"+w.Text[i:i+1]]
		rest := strings.TrimPrefix(w.Text[i+1:], "=")
		switch {
		case !listed:
			return takes, false
		case f.alone() && len(rest) < len(w.Text)-i-1: // -d=true
			if rest == "true" {
				c.given = append(c.given, containerGiven{flag: f})
			}
			return takes, rest == "true" || rest == "false"
		case f.alone():
			c.given = append(c.given, containerGiven{flag: f})
		case rest == "":
			return f, true
		default:
			c.given = append(c.given, containerGiven{f, CommandWord{Text: rest, Exact: w.Exact, One: w.One, Withheld: w.Withheld}})
			return takes, true
		}
	}
	return takes, true
}
