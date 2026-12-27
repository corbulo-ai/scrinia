# table.py <key.json> <run.jsonl>...: a line for each run: question, model, arm, repeat, true places found, true places known, places on neither list,
# dollars, seconds, turns, and a digest of the places it answered (the same digest: the same answer).
import hashlib, json, os, re, sys

key = json.load(open(sys.argv[1]))
must = set(key['must'])
may = must | set(key['may'])
for f in sys.argv[2:]:
    result = None
    for line in open(f):
        d = json.loads(line)
        if d.get('type') == 'result':
            result = d
    if result is None:
        sys.exit(f'{f}: the run has no result')
    got = {re.sub(r'^\./', '', a) + ':' + b for a, b in re.findall(r'([\w./@-]+\.go):(\d+)', result.get('result') or '')}
    question, model, arm, n = os.path.basename(f)[:-len('.jsonl')].rsplit('.', 3)
    digest = hashlib.sha256('\n'.join(sorted(got)).encode()).hexdigest()[:8]
    print(question, model, arm, n, len(got & must), len(must), len(got - may), f"{result['total_cost_usd']:.2f}",
          round(result['duration_ms'] / 1000), result['num_turns'], digest, sep='\t')
