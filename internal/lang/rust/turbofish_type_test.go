package rust

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
)

// TestTurbofishTypeParses (ruby's yjit/src/codegen.rs): a type path may write its generic arguments after
// `::` (perf_map: Rc::<RefCell::<Vec<(…)>>>, which rustc accepts). The grammar parsed that only in an expression,
// and with a tuple argument the error recovery took the rest of the file: the impl's method gen_outlined_exit surfaced outside
// its impl, declared as a free function beside the module's own gen_outlined_exit, and translate refused the unit
// ("two declarations with stable key …: Callable codegen::gen_outlined_exit and … codegen::gen_outlined_exit").
func TestTurbofishTypeParses(t *testing.T) {
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"yjit\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": "pub mod codegen;\n",
		"src/codegen.rs": `use std::cell::RefCell;
use std::rc::Rc;

pub struct JITState<'a> {
    num_locals: &'a u32,
    perf_map: Rc::<RefCell::<Vec<(u32, Option<u32>, String)>>>,
    block_abandoned: bool,
}

impl<'a> JITState<'a> {
    fn gen_outlined_exit(&mut self, pc: u32) -> Option<u32> {
        let result = gen_outlined_exit(pc, *self.num_locals);
        if result.is_none() {
            self.block_abandoned = true;
        }
        result
    }
}

pub fn gen_outlined_exit(pc: u32, num_locals: u32) -> Option<u32> {
    Some(pc + num_locals)
}
`,
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	var names []string
	for name := range tr.Bodies {
		names = append(names, name)
	}
	sort.Strings(names)
	require.Equal(t, []string{"codegen::JITState.gen_outlined_exit", "codegen::gen_outlined_exit"}, names,
		"the method is JITState's, the function the module's")
}
