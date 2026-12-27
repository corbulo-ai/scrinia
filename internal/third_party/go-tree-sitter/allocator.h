#include <stdlib.h>

#include <tree_sitter/api.h>

void *c_malloc_fn(size_t size);

void *c_calloc_fn(size_t num, size_t size);

void *c_realloc_fn(void *ptr, size_t size);

void c_free_fn(void *ptr);

// Local patch (PATCHES.md, "Measured parse"): heap accounting of one parse.

// Outcome of a measured call.
typedef enum {
  TS_GO_MEASURE_OK = 0,
  TS_GO_MEASURE_CUSTOM_ALLOCATOR = 1, // a custom allocator is installed: usable sizes are unknown
  TS_GO_MEASURE_LANGUAGE = 2,         // ts_parser_set_language rejected the grammar (ABI)
  TS_GO_MEASURE_CANCELLED = 3,        // the cancellation flag was set during the parse
  TS_GO_MEASURE_NO_TREE = 4,          // the parser returned no tree for another reason
  TS_GO_MEASURE_RANGE = 5,            // ts_parser_set_included_ranges rejected the range from the start offset
} TSGoMeasureStatus;

// Bytes the runtime allocated net of frees on the calling thread during one call, and the high-water mark.
typedef struct {
  long long retained;
  long long peak;
  int status;
} TSGoMeasure;

void ts_go_set_default_allocator(int is_default);

TSTree *ts_go_parse_measured(const TSLanguage *language, const char *string, uint32_t length, uint32_t from,
                             const size_t *cancellation_flag, TSGoMeasure *measure);

void ts_go_tree_delete_measured(TSTree *tree, TSGoMeasure *measure);
