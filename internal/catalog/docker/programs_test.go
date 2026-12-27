package docker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// wordsOf are the words of line; one between question marks is one the shell replaces a part of.
func wordsOf(line string) []catalog.CommandWord {
	var ws []catalog.CommandWord
	for _, w := range strings.Fields(line) {
		text := strings.Trim(w, "?")
		ws = append(ws, catalog.CommandWord{Text: text, Exact: text == w})
	}
	return ws
}

// told is what a command runs, as one line: what of it is set, in the order of catalog.Program.
func told(p catalog.Program) string {
	var out []string
	add := func(name string, vs ...string) {
		if len(vs) > 0 {
			out = append(out, name+" "+strings.Join(vs, " "))
		}
	}
	texts := func(ws []catalog.CommandWord) (s []string) {
		for _, w := range ws {
			s = append(s, w.Text)
		}
		return s
	}
	if p.Dir != "" {
		add("in", p.Dir)
	}
	add("files", p.Files...)
	add("also", p.Also...)
	add("sets", texts(p.Sets)...)
	add("command", texts(p.Rest)...)
	if s := p.Scripts; s != nil {
		runs := []string{"none"}
		for i, r := range s.Runs {
			if i == 0 {
				runs = nil
			}
			name := r.Name
			if r.Around {
				name += "?"
				if s.Sure {
					name = r.Name + "+"
				}
			}
			runs = append(runs, name)
		}
		add("scripts", runs...)
		if s.Else != "" {
			add("else", s.Else)
		}
		if s.Installed {
			add("or", "installed")
		}
	}
	if c := p.Compiles; c != nil {
		add("compiles", c.Config+c.File)
		if c.Nothing {
			add("writes", "nothing")
		}
	}
	add("args", texts(p.Args)...)
	return strings.Join(out, "; ")
}

const nodeNames = "files F F.js F.json F.node F/package.json F/index.js F/index.json F/index.node"

// TestPrograms: what each tool that runs something else runs, by its own documentation; "" where the rule does not say. A
// script marked + is run where the manifest states it, one marked ? may be.
func TestPrograms(t *testing.T) {
	t.Parallel()
	const installs = "preinstall install postinstall prepublish preprepare prepare postprepare"
	installed := func(mark string) string { return "scripts " + strings.ReplaceAll(installs, " ", mark+" ") + mark }
	for _, tc := range []struct{ line, want string }{
		{"node dist/x a -m", strings.ReplaceAll(nodeNames, "F", "dist/x") + "; args a -m"},
		{"/usr/local/bin/node --max-old-space-size=4096 --inspect -- x", strings.ReplaceAll(nodeNames, "F", "x")},
		{"nodejs x", strings.ReplaceAll(nodeNames, "F", "x")},
		{"node -r ./instrument.js --import=otel x", strings.ReplaceAll(nodeNames, "F", "x") + "; also ./instrument.js otel"},
		{"node -e x", ""},
		{"node --test x", ""},          // a flag no rule names: it may take the word after it
		{"node --env-file .env x", ""}, // the file may set NODE_OPTIONS
		{"node ?dist/$NAME?", ""},      // a variable
		{"node ?$NODE_FLAGS? x", ""},   // one that may be a flag
		{"node -r ?$HOOK? x", ""},      // a file loaded that the line does not say
		{"node", ""},                   // reads its standard input
		{"nodemon --watch src x", strings.ReplaceAll(nodeNames, "F", "x")},
		{"nodemon --exec go x", ""},
		{"tsx watch --clear-screen=false src/x.ts", "files src/x.ts"},
		{"tsx --tsconfig t.json src/x.ts", "files src/x.ts"},
		{"ts-node ./scripts/esbuild.ts --watch", "files ./scripts/esbuild.ts; args --watch"},
		{"ts-node -r tsconfig-paths/register -P t.json x.ts", "files x.ts; also tsconfig-paths/register"},
		{"python app.py --port 1", "files app.py; args --port 1"},
		{"python3.11 -u -X dev app.py", "files app.py"},
		{"pythonw app.py", ""},
		{"python3 -m a.b -c x", "files a/b/__main__.py a/b.py; args -c x"},
		{"python -I app.py", ""},
		{"python -c pass", ""},
		{"python -", ""},
		{"ruby -I lib app.rb", "files app.rb"},

		{"tini -- node x", "command node x"},
		{"/sbin/tini -g -e 143 -- node x", "command node x"},
		{"tini node -v", "command node -v"},
		{"tini", ""},
		{"dumb-init --rewrite 15:3 ./x", "command ./x"},
		{"env -u A -C /x B=1 python app.py C=2", "in /x; sets B=1; command python app.py C=2"},
		{"env -S x", ""},
		{"env -C ?$D? x", ""},
		{"cross-env ?A=$B? node x", "sets A=$B; command node x"},
		{"npx --yes tsx x.ts", "command tsx x.ts"},
		{"npx -c x", ""},
		{"npm exec -- tsx x.ts", "command tsx x.ts"},
		{"poetry run python -m p", "command python -m p"},
		{"uv run --frozen python x.py", "command python x.py"},
		{"uv run --with a x", ""},
		{"bundle exec ruby x.rb", "command ruby x.rb"},

		{"npm run build", "scripts prebuild+ build postbuild+"},
		{"npm run build --prefix frontend", "in frontend; scripts prebuild+ build postbuild+"},
		{"npm --prefix=frontend --silent run build", "in frontend; scripts prebuild+ build postbuild+"},
		{"npm run dev -- --host --prefix x", "scripts predev+ dev postdev+; args --host --prefix x"},
		{"npm run dev a b", "scripts predev+ dev postdev+; args a b"},
		{"npm run dev --host", ""},   // npm takes the flag for one of its own
		{"npm run dev ?$ARGS?", ""},  // it may be --prefix
		{"npm run -w api build", ""}, // a workspace
		{"npm run ?$S?", ""},         // a script a variable names
		{"npm run", ""},              // it lists them
		{"npm run build --ignore-scripts", "scripts build"},
		{"npm start", "scripts prestart+ start poststart+; else node server.js"},
		{"npm test", "scripts pretest+ test posttest+"},
		{"npm restart", ""},
		{"npm ci", installed("+")},
		{"npm ci --omit dev --no-audit", installed("+")},
		{"npm install -g pnpm", "scripts none"},
		{"npm ci --ignore-scripts", "scripts none"},
		{"npm --version", ""},
		{"npm publish", "in .; scripts prepublishOnly+ prepack+ prepare+ postpack+ publish+ postpublish+"},
		{"npm publish --access public ./dist --dry-run", "in ./dist; scripts prepublishOnly+ prepack+ prepare+ postpack+ publish+ postpublish+"},
		{"npm pack", "in .; scripts prepack+ prepare+ postpack+"},
		{"npm publish ./x.tgz", "scripts none"},
		{"npm publish x.tar.gz", "scripts none"},
		{"npm publish --ignore-scripts", "in .; scripts none"},
		{"npm publish dist", ""},       // a package of the registry
		{"npm publish a/b", ""},        // one of GitHub
		{"npm publish ?$DIR?", ""},     // a word that may be a flag
		{"npm publish ./a ./b", ""},    // it takes one
		{"npm publish -w api", ""},     // a workspace
		{"npm --prefix x publish", ""}, // it is the package of the directory it stands in all the same
		{"npm ci --dry-run", ""},       // the flag has an install run nothing
		{"pnpm publish", ""},           // its own scripts, which no rule states
		{"yarn", installed("?")},
		{"yarn --frozen-lockfile", installed("?")},
		{"yarn install --immutable", installed("?")},
		{"yarn build --watch", "scripts prebuild? build postbuild?; or installed; args --watch"},
		{"yarn --cwd ui run build", "in ui; scripts prebuild? build postbuild?; or installed"},
		{"yarn add x", ""},
		{"yarn workspace api build", ""},
		{"yarn install --network-timeout 120000", ""},
		{"pnpm run build --watch", "scripts prebuild? build postbuild?; args --watch"},
		{"pnpm start", "scripts prestart? start poststart?; else node server.js"},
		{"pnpm --filter api run build", ""},
		{"pnpm build", ""},

		{"tsc", "compiles tsconfig.json"},
		{"tsc -p tsconfig.build.json", "compiles tsconfig.build.json"},
		{"tsc --project=api", "compiles api"},
		{"tsc --noEmit", "compiles tsconfig.json; writes nothing"},
		{"tsc --noEmit false", ""},
		{"tsc --outDir x", ""},
		{"tsc -b", ""},
		{"tsc x.ts", ""},
		{"tsc -p ?$C?", ""},
		{"gunicorn app:app", ""},
	} {
		p, ok := catalog.ReadProgram(commands, wordsOf(tc.line))
		if tc.want == "" {
			require.False(t, ok, tc.line)
			continue
		}
		require.True(t, ok, tc.line)
		require.Equal(t, tc.want, told(p), tc.line)
	}
}

// What a tool that runs something else writes is not known by its rule alone, so a build step of it reads as a command no
// rule fits: one that may write any file.
func TestProgramsAreNoFileCommands(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"npm run build", "npm ci", "tsc", "node x", "env go build -o x ./cmd/x"} {
		_, ok := catalog.ReadCommand(commands, wordsOf(line))
		require.False(t, ok, line)
	}
}
