package python

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPlanView: a pyproject.toml's plan view holds what the library plan decodes of it and nothing else. An edit of
// a tool table the plan does not read ([tool.mypy]: Sentry's pull request) leaves it unchanged; an edit of a
// dependency, a dependency group, the build backend or a tool's package listing changes it. Any other manifest's
// view is its bytes, and so is a pyproject.toml that does not decode.
func TestPlanView(t *testing.T) {
	base := `[project]
name = "app"
version = "1.0"
dependencies = ["requests>=2"]

[project.optional-dependencies]
dev = ["pytest"]

[dependency-groups]
test = ["coverage"]

[build-system]
build-backend = "setuptools.build_meta"

[tool.setuptools]
packages = ["app"]

[[tool.mypy.overrides]]
module = ["app.a"]
`
	v := PlanView("svc/pyproject.toml", []byte(base))
	same := PlanView("svc/pyproject.toml", []byte(base+"\n[tool.ruff]\nline-length = 100\n"))
	require.Equal(t, string(v), string(same), "a tool table the plan does not read")
	mypy := PlanView("svc/pyproject.toml", []byte(replace(base, `module = ["app.a"]`, `module = ["app.a", "app.b"]`)))
	require.Equal(t, string(v), string(mypy), "[tool.mypy] module list")
	for name, edited := range map[string]string{
		"dependency":       replace(base, `"requests>=2"`, `"requests>=3"`),
		"optional":         replace(base, `dev = ["pytest"]`, `dev = ["pytest", "hypothesis"]`),
		"dependency group": replace(base, `test = ["coverage"]`, `test = ["coverage", "tox"]`),
		"build backend":    replace(base, `"setuptools.build_meta"`, `"hatchling.build"`),
		"package listing":  replace(base, `packages = ["app"]`, `packages = ["app", "lib"]`),
		"name":             replace(base, `name = "app"`, `name = "svc"`),
	} {
		require.NotEqual(t, string(v), string(PlanView("svc/pyproject.toml", []byte(edited))), name)
	}
	lock := []byte("version = 1\n")
	require.Equal(t, lock, PlanView("svc/uv.lock", lock), "a lockfile is its bytes")
	bad := []byte("[project\n")
	require.Equal(t, bad, PlanView("pyproject.toml", bad), "a pyproject.toml that does not decode is its bytes")
}

func replace(s, from, to string) string {
	out := ""
	for i := 0; i < len(s); {
		if len(s)-i >= len(from) && s[i:i+len(from)] == from {
			return out + to + s[i+len(from):]
		}
		out += string(s[i])
		i++
	}
	panic("replace: " + from + " not found")
}
