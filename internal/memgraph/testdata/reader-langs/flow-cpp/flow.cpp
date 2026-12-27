#include <stdexcept>
#include <vector>

struct Guard {
  ~Guard() {}
};

class Gate {
 public:
  bool open = false;
  long max = 0;
  long slots = 0;

  long fill(const std::vector<long>& xs) {
    if (!open) {
      return 0;
    }
    Guard g;
    long n = 0;
    for (long x : xs) {
      if (x < 0) {
        throw std::runtime_error("negative");
      }
      n += x;
    }
    if (n > max) {
      slots = max;
    } else {
      slots = n;
    }
    return n;
  }
};
