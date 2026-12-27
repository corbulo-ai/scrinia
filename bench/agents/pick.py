# pick.py <targets.json of impactkey> <prompt out> <key out> [no-grpc]: draws one function by a fixed seed among those whose callers lie in the most
# files (15 or more where there are any), and writes the question and its key. A function in generated code is not drawn; with no-grpc neither
# is one reached through generated gRPC handlers, as in a program of many services the key then has the handlers of all of them.
import json, os, random, sys

src, prompt, key = sys.argv[1:4]
grpc = 'no-grpc' not in sys.argv[4:]
generated = lambda p: '.pb.go' in p or '_gen.go' in p or 'wire' in p
t = [x for x in json.load(open(src)) if not generated(x['Place']) and (grpc or not any('.pb.go' in c for c in x['May']))]
least = min(15, max(x['Files'] for x in t))
x = random.Random(20261226).choice(sorted((x for x in t if x['Files'] >= least), key=lambda x: x['Place']))
name = x['Name'].replace('*', '').replace('(', '').replace(')', '').split('/')[-1]
text = open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'impact.txt')).read()
open(prompt, 'w').write(text.replace('NAME', name).replace('PLACE', x['Place']))
json.dump({'must': x['Callers'], 'may': x['May']}, open(key, 'w'))
print(name, x['Place'], 'callers', len(x['Callers']), 'files', x['Files'], 'depth', x['Depth'])
