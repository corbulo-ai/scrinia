package buildstep

// GitDirectory is where git keeps what it holds of a checkout.
const GitDirectory = ".git"

// GitKeeps are some of what git keeps in its directory, which no checkout is read with.
var GitKeeps = []string{"HEAD", "config", "index", "description", "hooks", "hooks/pre-commit.sample", "refs/heads/main", "objects/00/0123456789abcdef"}
