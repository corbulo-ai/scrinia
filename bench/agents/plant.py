# plant.py <repo> <seed> <n> <apply|list> <key file>: removes n releases of a lock, each a statement of its own, drawn at random from all of
# them in non-test code, at most one a function; the key has file:line of the removed statement and its text.
import sys,re,random,subprocess,json,os
repo,seed,n,mode,key=sys.argv[1],int(sys.argv[2]),int(sys.argv[3]),sys.argv[4],sys.argv[5]
files=[f for f in subprocess.check_output(['git','-C',repo,'ls-files','*.go'],text=True).split() if not f.endswith('_test.go') and not re.match(r'(test|plugin/test)/',f)]
c=[]
for f in files:
    L=open(os.path.join(repo,f)).read().split('\n'); fn=0
    for i,l in enumerate(L):
        if l.startswith('func '): fn=i+1
        if re.fullmatch(r'\s*(defer )?[\w.\[\]]+\.R?Unlock\(\)',l): c.append((f,i+1,fn,l.strip()))
random.Random(seed).shuffle(c); pick,seen=[],set()
for x in c:
    if (x[0],x[2]) not in seen and len(pick)<n: seen.add((x[0],x[2])); pick.append(x)
print(len(c),'releases'); [print(' ',*p) for p in sorted(pick)]
json.dump(sorted(pick),open(key,'w'))
if mode=='apply':
    for f,i,_,t in pick:
        p=os.path.join(repo,f); L=open(p).read().split('\n'); assert L[i-1].strip()==t
        L[i-1]=''; open(p,'w').write('\n'.join(L))   # the line stays, empty: no other line moves
