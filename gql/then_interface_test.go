package gql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// interfacePrograms are one program in each language with interfaces: Store is one that code outside may have more types of.
// Disk is the one type that has it, and Queue has two, Fast and Slow. Bare removes with
// nothing asked before, Asked asks first; each begins with begin.
var interfacePrograms = map[string]map[string]string{
	"go": {"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": `package m

type Store interface{ Remove(id string) }

type disk struct{}

func (disk) Remove(id string) {}

func NewStore() Store { return disk{} }

type Queue interface{ Drop(id string) }

type fast struct{}

func (fast) Drop(id string) {}

type slow struct{}

func (slow) Drop(id string) {}

func NewQueue(quick bool) Queue {
	if quick {
		return fast{}
	}
	return slow{}
}

type Service struct {
	store Store
	queue Queue
}

func New(quick bool) *Service { return &Service{store: NewStore(), queue: NewQueue(quick)} }

func (s *Service) begin(id string) {}
func (s *Service) allowed(id string) {}

func (s *Service) Bare(id string)       { s.begin(id); s.store.Remove(id) }
func (s *Service) Asked(id string)      { s.begin(id); s.allowed(id); s.store.Remove(id) }
func (s *Service) BareQueue(id string)  { s.begin(id); s.queue.Drop(id) }
func (s *Service) AskedQueue(id string) { s.begin(id); s.allowed(id); s.queue.Drop(id) }
`},
	"java": {"src/m/Store.java": "package m;\npublic interface Store { void Remove(String id); }\n",
		"src/m/disk.java":  "package m;\nclass disk implements Store { public void Remove(String id) {} }\n",
		"src/m/Queue.java": "package m;\npublic interface Queue { void Drop(String id); }\n",
		"src/m/fast.java":  "package m;\nclass fast implements Queue { public void Drop(String id) {} }\n",
		"src/m/slow.java":  "package m;\nclass slow implements Queue { public void Drop(String id) {} }\n",
		"src/m/Service.java": `package m;
public final class Service {
    private final Store store;
    private final Queue queue;
    public Service(boolean quick) {
        this.store = new disk();
        this.queue = quick ? new fast() : new slow();
    }
    void begin(String id) {}
    void allowed(String id) {}
    public void Bare(String id) { begin(id); store.Remove(id); }
    public void Asked(String id) { begin(id); allowed(id); store.Remove(id); }
    public void BareQueue(String id) { begin(id); queue.Drop(id); }
    public void AskedQueue(String id) { begin(id); allowed(id); queue.Drop(id); }
}
`},
	"typescript": {"tsconfig.json": `{"compilerOptions": {"strict": true, "target": "es2022", "module": "commonjs"}, "include": ["*.ts"]}`,
		"package.json": `{"name": "m", "version": "1.0.0"}`, "a.ts": `export interface Store { Remove(id: string): void }
class disk implements Store { Remove(id: string): void {} }
export interface Queue { Drop(id: string): void }
class fast implements Queue { Drop(id: string): void {} }
class slow implements Queue { Drop(id: string): void {} }
export class Service {
  private store: Store;
  private queue: Queue;
  constructor(quick: boolean) {
    this.store = new disk();
    this.queue = quick ? new fast() : new slow();
  }
  begin(id: string): void {}
  allowed(id: string): void {}
  Bare(id: string): void { this.begin(id); this.store.Remove(id); }
  Asked(id: string): void { this.begin(id); this.allowed(id); this.store.Remove(id); }
  BareQueue(id: string): void { this.begin(id); this.queue.Drop(id); }
  AskedQueue(id: string): void { this.begin(id); this.allowed(id); this.queue.Drop(id); }
}
`},
	"rust": {"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": `pub trait Store { fn Remove(&self, id: &str); }
struct disk;
impl Store for disk { fn Remove(&self, _id: &str) {} }
pub trait Queue { fn Drop(&self, id: &str); }
struct fast;
impl Queue for fast { fn Drop(&self, _id: &str) {} }
struct slow;
impl Queue for slow { fn Drop(&self, _id: &str) {} }
pub struct Service { store: Box<dyn Store>, queue: Box<dyn Queue> }
impl Service {
    pub fn new(quick: bool) -> Service {
        let queue: Box<dyn Queue> = if quick { Box::new(fast) } else { Box::new(slow) };
        Service { store: Box::new(disk), queue }
    }
    fn begin(&self, _id: &str) {}
    fn allowed(&self, _id: &str) {}
    pub fn Bare(&self, id: &str) { self.begin(id); self.store.Remove(id); }
    pub fn Asked(&self, id: &str) { self.begin(id); self.allowed(id); self.store.Remove(id); }
    pub fn BareQueue(&self, id: &str) { self.begin(id); self.queue.Drop(id); }
    pub fn AskedQueue(&self, id: &str) { self.begin(id); self.allowed(id); self.queue.Drop(id); }
}
`},
	"c++": {"a.cpp": `struct Store { virtual void Remove(int id) = 0; };
struct disk : Store { void Remove(int id) override {} };
struct Queue { virtual void Drop(int id) = 0; };
struct fast : Queue { void Drop(int id) override {} };
struct slow : Queue { void Drop(int id) override {} };
struct Service {
  Store *store;
  Queue *queue;
  Service(bool quick) : store(new disk()) {
    if (quick) queue = new fast(); else queue = new slow();
  }
  void begin(int id) {}
  void allowed(int id) {}
  void Bare(int id) { begin(id); store->Remove(id); }
  void Asked(int id) { begin(id); allowed(id); store->Remove(id); }
  void BareQueue(int id) { begin(id); queue->Drop(id); }
  void AskedQueue(int id) { begin(id); allowed(id); queue->Drop(id); }
};
`},
	"solidity": {"src/A.sol": `pragma solidity ^0.8.20;

interface Store { function Remove(uint256 id) external; }
contract disk is Store { function Remove(uint256 id) external override {} }
interface Queue { function Drop(uint256 id) external; }
contract fast is Queue { function Drop(uint256 id) external override {} }
contract slow is Queue { function Drop(uint256 id) external override {} }
contract Service {
    Store store;
    Queue queue;
    constructor(Store s, Queue q) { store = s; queue = q; }
    function begin(uint256 id) internal view {}
    function allowed(uint256 id) internal view {}
    function Bare(uint256 id) external { begin(id); store.Remove(id); }
    function Asked(uint256 id) external { begin(id); allowed(id); store.Remove(id); }
    function BareQueue(uint256 id) external { begin(id); queue.Drop(id); }
    function AskedQueue(uint256 id) external { begin(id); allowed(id); queue.Drop(id); }
}
`},
	"python": {"a.py": `from abc import ABC, abstractmethod


class Store(ABC):
    @abstractmethod
    def Remove(self, id: str) -> None: ...


class disk(Store):
    def Remove(self, id: str) -> None:
        pass


class Queue(ABC):
    @abstractmethod
    def Drop(self, id: str) -> None: ...


class fast(Queue):
    def Drop(self, id: str) -> None:
        pass


class slow(Queue):
    def Drop(self, id: str) -> None:
        pass


class Service:
    def __init__(self, store: Store, queue: Queue) -> None:
        self.store: Store = store
        self.queue: Queue = queue

    def begin(self, id: str) -> None:
        pass

    def allowed(self, id: str) -> None:
        pass

    def Bare(self, id: str) -> None:
        self.begin(id)
        self.store.Remove(id)

    def Asked(self, id: str) -> None:
        self.begin(id)
        self.allowed(id)
        self.store.Remove(id)

    def BareQueue(self, id: str) -> None:
        self.begin(id)
        self.queue.Drop(id)

    def AskedQueue(self, id: str) -> None:
        self.begin(id)
        self.allowed(id)
        self.queue.Drop(id)
`},
}

// TestGQL_ThenPastAnInterfacesMethod: whether a change made through an interface is reached with no check before it. The
// change is met by the name of the interface's method, and by the name of the one type's that the graph holds; by the name of
// one type's of two it may be the other's. That code outside may have another type of the interface does not make the call the
// check. In TypeScript and Python a member holds any function under any name, so there the call may be the check too.
func TestGQL_ThenPastAnInterfacesMethod(t *testing.T) {
	t.Parallel()
	for language, program := range interfacePrograms {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, language, program)
			for _, c := range [][3]string{
				{"Service.Bare", "Store.Remove", "Holds"}, {"Service.Asked", "Store.Remove", "Refuted"},
				{"Service.Bare", "disk.Remove", "Holds"}, {"Service.Asked", "disk.Remove", "Refuted"},
				{"Service.BareQueue", "Queue.Drop", "Holds"}, {"Service.AskedQueue", "Queue.Drop", "Refuted"},
				{"Service.BareQueue", "fast.Drop", "Unresolved"}, {"Service.AskedQueue", "fast.Drop", "Refuted"},
			} {
				if language == "rust" {
					c[1] = strings.NewReplacer("disk.", "<disk as Store>.", "fast.", "<fast as Queue>.").Replace(c[1])
				}
				if c[2] == "Holds" && (language == "typescript" || language == "python") {
					c[2] = "Unresolved"
				}
				got := fromBegin(t, rd, c[0], fmt.Sprintf(`past: then(callee: [%q], claim: SomePath, before: {callee: ["Service.allowed"]}) { result }`, c[1]))
				assert.Equal(t, c[2], got["past"].Result, "%v", c)
			}
		})
	}
}
