// Declarations of github.com/robfig/cron at v1.2.0 (declarations only, no body).

package cron

import (
	p1 "log"
	p0 "time"
)

type ConstantDelaySchedule struct{ Delay p0.Duration }

func (ConstantDelaySchedule) Next(t p0.Time) p0.Time

type Cron struct {
	entries  []*Entry
	stop     chan struct{}
	add      chan *Entry
	snapshot chan []*Entry
	running  bool
	ErrorLog *p1.Logger
	location *p0.Location
}

func (*Cron) AddFunc(spec string, cmd func()) error
func (*Cron) AddJob(spec string, cmd Job) error
func (*Cron) Schedule(schedule Schedule, cmd Job)
func (*Cron) Entries() []*Entry
func (*Cron) Location() *p0.Location
func (*Cron) Start()
func (*Cron) Run()
func (*Cron) runWithRecovery(j Job)
func (*Cron) run()
func (*Cron) logf(format string, args ...interface{})
func (*Cron) Stop()
func (*Cron) entrySnapshot() []*Entry
func (*Cron) now() p0.Time

const Descriptor ParseOption = 128
const Dom ParseOption = 8
const Dow ParseOption = 32
const DowOptional ParseOption = 64

type Entry struct {
	Schedule Schedule
	Next     p0.Time
	Prev     p0.Time
	Job      Job
}

func Every(duration p0.Duration) ConstantDelaySchedule

type FuncJob func()

func (FuncJob) Run()

const Hour ParseOption = 4

type Job interface{ Run() }

const Minute ParseOption = 2
const Month ParseOption = 16

func New() *Cron
func NewParser(options ParseOption) Parser
func NewWithLocation(location *p0.Location) *Cron
func Parse(spec string) (Schedule, error)

type ParseOption int

func ParseStandard(standardSpec string) (Schedule, error)

type Parser struct {
	options   ParseOption
	optionals int
}

func (Parser) Parse(spec string) (Schedule, error)

type Schedule interface{ Next(p0.Time) p0.Time }

const Second ParseOption = 1

type SpecSchedule struct {
	Second uint64
	Minute uint64
	Hour   uint64
	Dom    uint64
	Month  uint64
	Dow    uint64
}

func (*SpecSchedule) Next(t p0.Time) p0.Time
