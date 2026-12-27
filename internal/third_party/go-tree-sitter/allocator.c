#include <stdatomic.h>

#if defined(__APPLE__)
#include <malloc/malloc.h>
#define ts_go_usable_size(p) malloc_size(p)
#elif defined(_WIN32)
#include <malloc.h>
#define ts_go_usable_size(p) _msize(p)
#else
#include <malloc.h>
#define ts_go_usable_size(p) malloc_usable_size(p)
#endif

#include "allocator.h"

extern void *go_malloc(size_t size);
extern void *go_calloc(size_t num, size_t size);
extern void *go_realloc(void *ptr, size_t size);
extern void go_free(void *ptr);

// Local patch (PATCHES.md, "Measured parse"). A measured call runs entirely inside one C call, so every allocation
// the runtime makes for it happens on the calling OS thread: a thread-local counter attributes them to that call
// alone, however many parses run concurrently on other threads. Sizes are the C allocator's usable sizes, read on
// allocation and again on free, so a block counts the same both ways; they are only known while the default
// (C library) allocator is installed.
typedef struct {
  int on;
  long long live;
  long long peak;
} ts_go_counter;

static _Thread_local ts_go_counter ts_go_count;
static atomic_int ts_go_default = 1;

static void ts_go_add(long long n) {
  ts_go_count.live += n;
  if (ts_go_count.live > ts_go_count.peak) {
    ts_go_count.peak = ts_go_count.live;
  }
}

// ts_go_c_library reports that the C library's allocator is installed. The wrappers then call it themselves: by the Go
// functions that would, each allocation enters Go and leaves it again, which costs several times what the parse of a
// token does.
static int ts_go_c_library(void) { return atomic_load_explicit(&ts_go_default, memory_order_relaxed); }

static void *ts_go_realloc(void *ptr, size_t size) {
  return ts_go_c_library() ? realloc(ptr, size) : go_realloc(ptr, size);
}

void *c_malloc_fn(size_t size) {
  void *p = ts_go_c_library() ? malloc(size) : go_malloc(size);
  if (ts_go_count.on && p) {
    ts_go_add((long long)ts_go_usable_size(p));
  }
  return p;
}

void *c_calloc_fn(size_t num, size_t size) {
  void *p = ts_go_c_library() ? calloc(num, size) : go_calloc(num, size);
  if (ts_go_count.on && p) {
    ts_go_add((long long)ts_go_usable_size(p));
  }
  return p;
}

void *c_realloc_fn(void *ptr, size_t size) {
  if (!ts_go_count.on) {
    return ts_go_realloc(ptr, size);
  }
  long long old = ptr ? (long long)ts_go_usable_size(ptr) : 0;
  void *p = ts_go_realloc(ptr, size);
  if (p) {
    ts_go_add((long long)ts_go_usable_size(p) - old);
  } else if (size == 0 && ptr) {
    ts_go_add(-old);
  }
  return p;
}

void c_free_fn(void *ptr) {
  if (ts_go_count.on && ptr) {
    ts_go_add(-(long long)ts_go_usable_size(ptr));
  }
  if (ts_go_c_library()) {
    free(ptr);
  } else {
    go_free(ptr);
  }
}

void ts_go_set_default_allocator(int is_default) { atomic_store(&ts_go_default, is_default); }

static int ts_go_begin(TSGoMeasure *measure) {
  measure->retained = 0;
  measure->peak = 0;
  measure->status = TS_GO_MEASURE_OK;
  if (!atomic_load(&ts_go_default)) {
    measure->status = TS_GO_MEASURE_CUSTOM_ALLOCATOR;
    return 0;
  }
  ts_go_count = (ts_go_counter){1, 0, 0};
  return 1;
}

static void ts_go_end(TSGoMeasure *measure) {
  ts_go_count.on = 0;
  measure->retained = ts_go_count.live;
  measure->peak = ts_go_count.peak;
}

// ts_go_parse_measured creates a parser, binds language, parses string and deletes the parser, all in one window:
// what the window retains is exactly the returned tree. When from is not 0 the parser reads string from byte from
// on (one included range [from, length)): the bytes before it are never read, and node offsets stay string's.
TSTree *ts_go_parse_measured(const TSLanguage *language, const char *string, uint32_t length, uint32_t from,
                             const size_t *cancellation_flag, TSGoMeasure *measure) {
  if (!ts_go_begin(measure)) {
    return NULL;
  }
  TSTree *tree = NULL;
  TSParser *parser = ts_parser_new();
  if (!ts_parser_set_language(parser, language)) {
    measure->status = TS_GO_MEASURE_LANGUAGE;
  } else {
    ts_parser_set_cancellation_flag(parser, cancellation_flag);
    if (from != 0) {
      TSRange range = {
          .start_point = {0, from},
          .end_point = {UINT32_MAX, UINT32_MAX},
          .start_byte = from,
          .end_byte = length,
      };
      if (!ts_parser_set_included_ranges(parser, &range, 1)) {
        measure->status = TS_GO_MEASURE_RANGE;
      }
    }
    if (measure->status == TS_GO_MEASURE_OK) {
      tree = ts_parser_parse_string(parser, NULL, string, length);
    }
    if (!tree && measure->status == TS_GO_MEASURE_OK) {
      measure->status = cancellation_flag && *(const volatile size_t *)cancellation_flag ? TS_GO_MEASURE_CANCELLED
                                                                                           : TS_GO_MEASURE_NO_TREE;
    }
  }
  ts_parser_delete(parser);
  ts_go_end(measure);
  return tree;
}

// ts_go_tree_delete_measured deletes tree; measure->retained is minus the bytes the deletion freed.
void ts_go_tree_delete_measured(TSTree *tree, TSGoMeasure *measure) {
  if (!ts_go_begin(measure)) {
    ts_tree_delete(tree);
    return;
  }
  ts_tree_delete(tree);
  ts_go_end(measure);
}
