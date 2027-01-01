package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestChangesInside: a read of a field whose function changes what is in the value says so, in each language that has fields; a read that
// only looks into the value, or stores it elsewhere, does not.
func TestChangesInside(t *testing.T) {
	t.Parallel()
	for language, c := range map[string]struct {
		files map[string]string
		field string
		want  map[string]bool // by the line of the read
	}{
		"go": {map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

type S struct {
	jobs map[int][]int
	list []int
}

func (s *S) Put(k int, v []int) { s.jobs[k] = v }
func (s *S) Drop(k int) { delete(s.jobs, k) }
func (s *S) Get(k int) []int { return s.jobs[k] }
func (s *S) Local(k int) {
	jobs := s.jobs
	jobs[k] = nil
}
func (s *S) Inner(k int) { s.jobs[k][0] = 1 }
func (s *S) Kept(all []map[int][]int) { all[0] = s.jobs }
func (s *S) Size() int { return len(s.jobs) }
`}, "S.jobs", map[string]bool{"m.go:8": true, "m.go:9": true, "m.go:10": false, "m.go:12": true, "m.go:15": true, "m.go:16": false, "m.go:17": false}},
		"go slice": {map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

type S struct{ list []int }

func (s *S) Add(n int) { s.list = append(s.list, n) }
func (s *S) Cut(i int) { s.list = append(s.list[:i], s.list[i+1:]...) }
func (s *S) Fill(from []int) { copy(s.list, from) }
func (s *S) Out(to []int) { copy(to, s.list) }
func (s *S) Join(to []int) []int { return append(to, s.list...) }
`}, "S.list", map[string]bool{"m.go:5": true, "m.go:6": true, "m.go:7": true, "m.go:8": false, "m.go:9": false}},
		"python": {map[string]string{"m.py": `class S:
    def __init__(self):
        self.jobs = {}

    def put(self, k, v):
        self.jobs[k] = v

    def drop(self, k):
        del self.jobs[k]

    def get(self, k):
        return self.jobs[k]
`}, "S.jobs", map[string]bool{"m.py:6": true, "m.py:9": true, "m.py:12": false}},
		"typescript": {map[string]string{"package.json": `{"name": "m"}`, "tsconfig.json": `{"compilerOptions": {"strict": true}, "include": ["*.ts"]}`, "m.ts": `export class S {
  jobs: Record<string, number> = {};
  put(k: string, v: number) { this.jobs[k] = v; }
  drop(k: string) { delete this.jobs[k]; }
  get(k: string) { return this.jobs[k]; }
}
`}, "S.jobs", map[string]bool{"m.ts:3": true, "m.ts:4": true, "m.ts:5": false}},
		"java": {map[string]string{"src/main/java/m/S.java": `package m;
class S {
  int[] jobs = new int[4];
  void put(int k, int v) { jobs[k] = v; }
  int get(int k) { return jobs[k]; }
}
`}, "S.jobs", map[string]bool{"src/main/java/m/S.java:4": true, "src/main/java/m/S.java:5": false}},
		"ruby": {map[string]string{"m.rb": `class S
  def initialize
    @jobs = {}
  end

  def put(k, v)
    @jobs[k] = v
  end

  def get(k)
    @jobs[k]
  end
end
`}, "S.@jobs", map[string]bool{"m.rb:7": true, "m.rb:11": false}},
		"solidity": {map[string]string{"src/S.sol": `pragma solidity ^0.8.20;
contract S {
    mapping(address => uint256) jobs;
    function put(uint256 v) external { jobs[msg.sender] = v; }
    function drop() external { delete jobs[msg.sender]; }
    function get() external view returns (uint256) { return jobs[msg.sender]; }
}
`}, "S.jobs", map[string]bool{"src/S.sol:4": true, "src/S.sol:5": true, "src/S.sol:6": false}},
		"rust": {map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": `pub struct S { jobs: [i32; 4] }
impl S {
    pub fn put(&mut self, k: usize, v: i32) { self.jobs[k] = v; }
    pub fn get(&self, k: usize) -> i32 { self.jobs[k] }
}
`}, "S.jobs", map[string]bool{"src/lib.rs:3": true, "src/lib.rs:4": false}},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			var got struct {
				Fields gqlRows[struct {
					Name    string
					Readers gqlRows[struct {
						Place         string
						Op            string
						ChangesInside *bool
					}]
					Writers gqlRows[struct{ ChangesInside *bool }]
				}]
			}
			askGQL(t.Context(), t, languageReader(t, language, c.files), newSession(t), `{ fields(named: "`+c.field+`", match: EndsWith) { rows { name readers { rows(first: 100) { place op changesInside } } writers { rows { changesInside } } } } }`, &got)
			require.Len(t, got.Fields.Rows, 1)
			reads := map[string]bool{}
			for _, r := range got.Fields.Rows[0].Readers.Rows {
				require.True(t, r.ChangesInside != nil || r.Op == "AddrField", "%s %s", r.Place, r.Op)
				reads[r.Place] = reads[r.Place] || r.ChangesInside != nil && *r.ChangesInside
			}
			require.Equal(t, c.want, reads)
			for _, w := range got.Fields.Rows[0].Writers.Rows {
				require.Nil(t, w.ChangesInside)
			}
		})
	}
}
