#!/bin/bash
# run.sh <question file> <checkout> <arm: plain|graph> <model: opus|sonnet|haiku> <out dir> <repeat>
# One headless run of Claude Code in a fresh session: read-only tools, 20 minutes, 4 dollars. The arm "graph" also has scrinia (on PATH, with
# SCRINIA_HOME set) and the prompt of docs/agents.md.
set -u
here=$(cd "$(dirname "$0")" && pwd)
q=$(realpath "$1") arm=$3 model=$4 out=$(realpath "$5") name=$(basename "$1" .txt).$4.$3.$6
cd "$2" || exit 1
allow="Read Grep Glob Bash(grep:*) Bash(rg:*) Bash(sed -n:*) Bash(cat:*) Bash(ls:*) Bash(head:*) Bash(wc:*) Bash(find:*) Bash(sort:*) Bash(cut:*) Bash(awk:*)"
extra=()
if [ "$arm" = graph ]; then
  allow="$allow Bash(scrinia:*)"
  extra=(--append-system-prompt "$(sed -n 's/^> \{0,1\}//p' "$here/../../docs/agents.md")")
fi
timeout 1200 claude -p --model "$model" --output-format stream-json --verbose --setting-sources "" --strict-mcp-config --disable-slash-commands \
  --no-session-persistence --max-budget-usd 4 --permission-mode dontAsk --tools "Bash,Read,Grep,Glob" "${extra[@]}" --allowedTools "$allow" \
  < "$q" > "$out/$name.jsonl"
