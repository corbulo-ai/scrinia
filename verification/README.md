# verification

This package tree tests rules about code, such as "Nothing is divided by zero", at every location of an indexed repository where they apply.

- `rules/`: the rule files. `kinds/`: the text of all rules, and the targets they are about.
- `model/`: the form of a model. `bindings/`: what the code graph's vocabulary means in one.
- `function/`, `component/`: the reasoning about functions and about locks.
- `smt/`, `tlc/`: the solvers Z3 and TLC.

Start with [docs/verification/README.md](../docs/verification/README.md). To change the code, read [architecture.md](../docs/verification/architecture.md).
