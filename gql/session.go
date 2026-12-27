package gql

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Session holds the answer ids of one agent: the recipe of each, and the generation
// they were made on. Ids name the same answer for the session's life; a session on another generation refuses.
type Session struct {
	path string // the file the session is kept in; "" keeps it in memory only

	Generation string            `json:"generation"`
	Next       int               `json:"next"`
	Answers    map[string]answer `json:"answers"`
}

type answer struct {
	Recipe recipe `json:"recipe"`
	Kind   string `json:"kind"` // the row type: Function, Op, Condition, Origin, Route, Field, File, Verdict, Cohort
}

// ErrStale means the session's answers were made on another generation; start a new session.
var ErrStale = errors.New("the session's answers were made on another generation; start a new session")

// OpenSession reads the session kept in dir (a new one when the directory holds none); dir "" is a session in memory.
func OpenSession(dir string) (*Session, error) {
	s := &Session{Next: 1, Answers: map[string]answer{}}
	if dir == "" {
		return s, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("gql: the session directory: %w", err)
	}
	s.path = filepath.Join(dir, "answers.json")
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("gql: reading the session: %w", err)
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("gql: the session file %s: %w", s.path, err)
	}
	if s.Answers == nil {
		s.Answers = map[string]answer{}
	}
	return s, nil
}

// Save writes the session back to its file.
func (s *Session) Save() error {
	if s.path == "" {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("gql: writing the session: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return fmt.Errorf("gql: writing the session: %w", err)
	}
	return os.Rename(tmp, s.path)
}

// pin records the generation of the session's first answer and refuses any other.
func (s *Session) pin(generation string) error {
	switch s.Generation {
	case "":
		s.Generation = generation
	case generation:
	default:
		return ErrStale
	}
	return nil
}

func (s *Session) add(r recipe, kind string) string {
	id := "a" + strconv.Itoa(s.Next)
	s.Next++
	s.Answers[id] = answer{Recipe: r, Kind: kind}
	return id
}

func (s *Session) get(id string) (answer, error) {
	a, ok := s.Answers[id]
	if !ok {
		ids := make([]string, 0, len(s.Answers))
		for k := range s.Answers {
			ids = append(ids, k)
		}
		slices.SortFunc(ids, func(a, b string) int { return numberOf(a) - numberOf(b) })
		if len(ids) > namedIDs {
			ids = ids[len(ids)-namedIDs:]
		}
		known := "none"
		if len(ids) > 0 {
			known = strings.Join(ids, ", ")
		}
		return answer{}, fmt.Errorf("unknown answer %s: the answers of this session are %s", id, known)
	}
	return a, nil
}

// namedIDs is how many of the session's latest ids a refusal of an unknown id names.
const namedIDs = 12

func numberOf(id string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "a"))
	if err != nil {
		return 0
	}
	return n
}
