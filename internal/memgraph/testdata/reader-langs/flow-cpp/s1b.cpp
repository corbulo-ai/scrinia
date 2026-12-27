// Stored-flow holes for the behaviour-model slice S1b, read with Function.flow; not fixed by S1.
// bump: std::lock_guard is a library RAII type: its construction holds no constructor call (no lock) and no exit
// runs its destructor (no finaliser region, no unlock).
// jump: goto is a plain CNext jump back to the label: no CGoto edge kind, no Labeled region.
#include <mutex>

std::mutex mu;
long counter = 0;

void bump(bool fail) {
  std::lock_guard<std::mutex> g(mu);
  if (fail) {
    return;
  }
  counter++;
}

int jump(int n) {
  int i = 0;
again:
  i++;
  if (i < n) {
    goto again;
  }
  return i;
}
