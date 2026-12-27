package shape

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ownSource is this package's own Go: the input of the shape language's code version.
//
//go:embed *.go
var ownSource embed.FS

// ID is the shape language's identity: a value no language package declares (kit/front's test language is 250).
const ID model.LanguageID = 251

// constructRow is the shape language's one construct row: every node of a shape program is translated by it.
const constructRow uint16 = 1

// Source is a checkout of shape programs, one file each (File(Module)).
type Source map[string]Program

// Files are the source's files and their text.
func (s Source) Files() (map[string][]byte, error) {
	out := map[string][]byte{}
	for path, p := range s {
		_, text, err := Tree(p)
		if err != nil {
			return nil, err
		}
		out[path] = text
	}
	return out, nil
}

// Add puts program p in the checkout under its module's file.
func (s Source) Add(p Program) { s[File(p.Module)] = p }

// hooks are the shape language on the kit: its compiler is Tree.
type hooks struct{ src Source }

// Language is the shape language over the programs of src: a language on the kit (kit/front), whose files are the
// programs' text and whose checked trees are built from the programs themselves, with no parser.
func Language(src Source) (lang.Language, error) {
	l, err := front.New(&hooks{src: src})
	if err != nil {
		return nil, err
	}
	return &language{Language: l}, nil
}

// language is the kit's language for the shape programs, with the events and effects of its own constructs (ext.go).
type language struct{ *front.Language }

// OwnEvents are the concurrency events the shape language's own constructs are (lang.OwnEvents): a channel send and
// receive, and a spawned call.
func (*language) OwnEvents() []model.EventKind {
	return []model.EventKind{model.EventSend, model.EventReceive, model.EventSpawnStmt}
}

// OwnEffects are the effects its own constructs carry (lang.OwnEffects): a spawned call spawns; a channel operation
// that needs a partner blocks.
func (*language) OwnEffects() []model.LabelKind {
	return []model.LabelKind{model.LabelSpawn, model.LabelBlocking}
}

func (*hooks) ID() model.LanguageID { return ID }
func (*hooks) Name() string         { return "shape" }
func (*hooks) Package() string      { return "shape/program" }
func (*hooks) Code() ([32]byte, error) {
	own, err := codeversion.Of(ownSource)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(own[:]), nil
}
func (*hooks) Emitter() []byte                              { return []byte("shape") }
func (*hooks) Claims(p string) bool                         { return strings.HasSuffix(p, ".shape") }
func (*hooks) Compiled(string) bool                         { return true }
func (*hooks) Runtime(string) bool                          { return false }
func (*hooks) EntryRuns(model.CallableRole) model.EntryRuns { return model.RunsUnstated }
func (*hooks) Profile() model.Profile                       { return model.Profile{} }
func (*hooks) FunctionRow() uint16                          { return constructRow }
func (*hooks) Access() model.DeclaredAccess                 { return model.DeclaredAccessNone }
func (*hooks) Rows() []translate.Row {
	return []translate.Row{{No: constructRow, Name: "shape construct", Status: translate.StatusModeled}}
}

func (*hooks) Classify(string, []byte) (lang.Classification, error) {
	return lang.Classification{Class: model.CodeClassSource, Role: lang.RoleSource}, nil
}

// Emit is the file's own text: the program is its checked tree already.
func (*hooks) Emit(_ context.Context, dir, path string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil {
		return nil, fmt.Errorf("shape: reading %s: %w", path, err)
	}
	return b, nil
}

// Trees are the programs of the emitted files, each checked against the text it was written as.
func (h *hooks) Trees(outs []front.Output) ([]*ctree.File, error) {
	var files []*ctree.File
	for _, o := range outs {
		p, ok := h.src[o.Path]
		if !ok {
			return nil, fmt.Errorf("shape: %s is no program of the checkout", o.Path)
		}
		f, text, err := Tree(p)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(text, o.Bytes) {
			return nil, fmt.Errorf("shape: %s is not the text of its program", o.Path)
		}
		files = append(files, f)
	}
	return files, nil
}
