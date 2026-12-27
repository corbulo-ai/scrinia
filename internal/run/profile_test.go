package run

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// stepClock advances one second per reading: a phase that reads it twice lasts one second.
type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Second)
	return c.t
}

// A profile sums each phase over its runs (a fixed point's passes), keeps the slowest ProfileSlowest questions
// slowest first (ties by id), counts every question and its steps, and states all of it as the unit's coverage lines.
func TestProfile_phasesAndSlowestQuestions(t *testing.T) {
	clk := &stepClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	p := NewProfile(clk.Now)
	p.Phase("origins")()
	p.Phase("rows")()
	p.Phase("origins")()
	for i := range ProfileSlowest + 5 {
		p.Question(fmt.Sprintf("v:%02d", i), time.Duration(i)*time.Millisecond, int64(10*i))
	}
	p.Question("v:tie", 14*time.Millisecond, 1) // as slow as v:14: ordered by id after it

	ph := p.Phases()
	require.Len(t, ph, 2)
	require.Equal(t, "origins", ph[0].Name)
	require.Equal(t, 2*time.Second, ph[0].Wall, "summed over its two runs")
	require.Equal(t, int64(2), ph[0].Runs)
	require.Equal(t, time.Second, ph[1].Wall)

	slowest, questions, steps := p.Slowest()
	require.Len(t, slowest, ProfileSlowest)
	require.Equal(t, "v:14", slowest[0].ID)
	require.Equal(t, "v:tie", slowest[1].ID)
	require.Equal(t, int64(ProfileSlowest+6), questions)
	var want int64 = 1
	for i := range ProfileSlowest + 5 {
		want += int64(10 * i)
	}
	require.Equal(t, want, steps, "every question's steps, kept or not")

	lines := p.Lines(model.StagePublish, "sync run")
	byLabel := map[string]int64{}
	for _, l := range lines {
		require.Equal(t, model.StagePublish, l.Stage)
		require.True(t, l.Written, l.Label)
		require.True(t, strings.HasPrefix(l.Label, "sync run "), l.Label)
		byLabel[l.Label] = l.N
	}
	require.Equal(t, int64(2_000_000), byLabel["sync run phase origins wall microseconds"])
	require.Contains(t, byLabel, "sync run phase origins cpu microseconds")
	require.Equal(t, int64(2), byLabel["sync run phase origins runs"])
	require.NotContains(t, byLabel, "sync run phase rows runs", "a phase run once states no runs")
	require.Equal(t, int64(14_000), byLabel["sync run slowest question 1 v:14 microseconds"])
	require.Equal(t, int64(140), byLabel["sync run slowest question 1 v:14 steps"])
	require.Equal(t, int64(ProfileSlowest+6), byLabel["sync run questions"])
}

// A nil profile records nothing and states nothing: a run with no unit to account to.
func TestProfile_nil(t *testing.T) {
	var p *Profile
	p.Phase("x")()
	p.Question("q", time.Second, 1)
	require.True(t, p.Now().IsZero())
	require.Empty(t, p.Lines(model.StagePublish, "u"))
}

// Questions recorded from concurrent goroutines (a unit's fan-out) are all counted, and the kept set is the one a
// serial recording keeps.
func TestProfile_concurrentQuestions(t *testing.T) {
	clk := &stepClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	serial, conc := NewProfile(clk.Now), NewProfile(clk.Now)
	const n = 200
	for i := range n {
		serial.Question(fmt.Sprintf("v:%03d", i), time.Duration(i%37)*time.Millisecond, int64(i))
	}
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < n; i += 8 {
				conc.Question(fmt.Sprintf("v:%03d", i), time.Duration(i%37)*time.Millisecond, int64(i))
			}
		}()
	}
	wg.Wait()
	s1, q1, st1 := serial.Slowest()
	s2, q2, st2 := conc.Slowest()
	require.Equal(t, s1, s2)
	require.Equal(t, q1, q2)
	require.Equal(t, st1, st2)
}
