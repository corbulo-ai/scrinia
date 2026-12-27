#include <algorithm>
#include <vector>

// sortThrows: the comparison throws inside std::sort; nothing catches it.
static void sortThrows(std::vector<int>& xs) {
  std::sort(xs.begin(), xs.end(), [](int a, int b) -> bool {
    throw a + b;
  });
}

// sortSafe: the same throw inside a try, whose catch covers std::sort's call.
static bool sortSafe(std::vector<int>& xs) {
  try {
    std::sort(xs.begin(), xs.end(), [](int a, int b) -> bool {
      throw a - b;
    });
    return true;
  } catch (...) {
    return false;
  }
}

int main() {
  std::vector<int> xs{2, 1};
  sortThrows(xs);
  sortSafe(xs);
  return 0;
}
