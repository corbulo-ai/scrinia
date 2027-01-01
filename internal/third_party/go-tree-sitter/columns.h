#include <tree_sitter/api.h>

// Local patch (PATCHES.md, "Tree columns").

enum {
  TS_GO_NAMED = 1,
  TS_GO_EXTRA = 2,
  TS_GO_ERROR = 4,
  TS_GO_MISSING = 8,
  TS_GO_HAS_ERROR = 16,
};

// ts_go_columns writes the nodes of root's subtree, depth first, into the columns, each of length rows, and returns how
// many there are: more than length when they did not fit, of which none past length is written.
uint32_t ts_go_columns(TSNode root, uint32_t length, uint16_t *kind, uint16_t *field, uint32_t *start, uint32_t *end,
                       uint8_t *flags, int32_t *parent, int32_t *first, int32_t *next);

// What ts_go_select does with a node of a kind.
enum {
  TS_GO_PICK = 1,  // it is given
  TS_GO_SCOPE = 2, // the nodes that begin before its end are in it
};

// ts_go_select gives, depth first, the nodes of root's subtree whose kind pick (by symbol, kinds long) has TS_GO_PICK for,
// and every ERROR and MISSING node, below which it does not look. scope is the symbol of the last TS_GO_SCOPE node begun
// that a node beginning at or after its end, and ending after it, has not ended (-1: none). It returns how many nodes there
// are; none past length is written.
uint32_t ts_go_select(TSNode root, const uint8_t *pick, uint32_t kinds, uint32_t length, TSNode *nodes, int32_t *scope);

// ts_go_children writes the children of node, in order, the named ones alone where named is not 0, and returns how many there are; none past
// length is written.
uint32_t ts_go_children(TSNode node, int named, uint32_t length, TSNode *nodes);
