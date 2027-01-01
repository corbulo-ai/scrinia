#include "columns.h"

#include <stdlib.h>

// Local patch (PATCHES.md, "Tree columns").

uint32_t ts_go_columns(TSNode root, uint32_t length, uint16_t *kind, uint16_t *field, uint32_t *start, uint32_t *end,
                       uint8_t *flags, int32_t *parent, int32_t *first, int32_t *next) {
  TSTreeCursor cursor = ts_tree_cursor_new(root);
  uint32_t row = 0;
  int32_t up = -1;     // the parent of the node at the cursor
  int32_t before = -1; // its previous sibling
  for (;;) {
    int32_t here = (int32_t)row;
    if (row < length) {
      TSNode node = ts_tree_cursor_current_node(&cursor);
      kind[row] = ts_node_symbol(node);
      field[row] = ts_tree_cursor_current_field_id(&cursor);
      start[row] = ts_node_start_byte(node);
      end[row] = ts_node_end_byte(node);
      flags[row] = (uint8_t)((ts_node_is_named(node) ? TS_GO_NAMED : 0) | (ts_node_is_extra(node) ? TS_GO_EXTRA : 0) |
                             (ts_node_is_error(node) ? TS_GO_ERROR : 0) | (ts_node_is_missing(node) ? TS_GO_MISSING : 0) |
                             (ts_node_has_error(node) ? TS_GO_HAS_ERROR : 0));
      parent[row] = up;
      first[row] = -1;
      next[row] = -1;
      if (before >= 0) {
        next[before] = here;
      } else if (up >= 0) {
        first[up] = here;
      }
    } else {
      break; // the count was wrong: the caller fails, and no row outside the columns is linked
    }
    row++;
    if (ts_tree_cursor_goto_first_child(&cursor)) {
      up = here;
      before = -1;
      continue;
    }
    int done = 0;
    before = here;
    while (!ts_tree_cursor_goto_next_sibling(&cursor)) {
      if (!ts_tree_cursor_goto_parent(&cursor)) {
        done = 1;
        break;
      }
      before = up;
      up = parent[up];
    }
    if (done) {
      ts_tree_cursor_delete(&cursor);
      return row;
    }
  }
  ts_tree_cursor_delete(&cursor);
  return row + 1;
}

typedef struct {
  uint32_t end;
  int32_t symbol;
} Scope;

uint32_t ts_go_select(TSNode root, const uint8_t *pick, uint32_t kinds, uint32_t length, TSNode *nodes, int32_t *scope) {
  TSTreeCursor cursor = ts_tree_cursor_new(root);
  uint32_t found = 0, depth = 0, room = 64;
  Scope *scopes = malloc(room * sizeof(Scope));
  if (!scopes) {
    abort(); // as Go does without memory
  }
  for (;;) {
    TSNode node = ts_tree_cursor_current_node(&cursor);
    uint32_t start = ts_node_start_byte(node), end = ts_node_end_byte(node);
    while (depth > 0 && start >= scopes[depth - 1].end && end > scopes[depth - 1].end) {
      depth--;
    }
    TSSymbol symbol = ts_node_symbol(node);
    uint8_t what = symbol < kinds ? pick[symbol] : 0;
    int broken = ts_node_is_error(node) || ts_node_is_missing(node);
    if (broken || (what & TS_GO_PICK)) {
      if (found < length) {
        nodes[found] = node;
        scope[found] = depth > 0 ? scopes[depth - 1].symbol : -1;
      }
      found++;
    }
    if (what & TS_GO_SCOPE) {
      if (depth == room) {
        room *= 2;
        scopes = realloc(scopes, room * sizeof(Scope));
        if (!scopes) {
          abort();
        }
      }
      scopes[depth].end = end;
      scopes[depth].symbol = symbol;
      depth++;
    }
    if (!broken && ts_tree_cursor_goto_first_child(&cursor)) {
      continue;
    }
    while (!ts_tree_cursor_goto_next_sibling(&cursor)) {
      if (!ts_tree_cursor_goto_parent(&cursor)) {
        free(scopes);
        ts_tree_cursor_delete(&cursor);
        return found;
      }
    }
  }
}

uint32_t ts_go_children(TSNode node, int named, uint32_t length, TSNode *nodes) {
  TSTreeCursor cursor = ts_tree_cursor_new(node);
  uint32_t found = 0;
  if (ts_tree_cursor_goto_first_child(&cursor)) {
    do {
      TSNode child = ts_tree_cursor_current_node(&cursor);
      if (named && !ts_node_is_named(child)) {
        continue;
      }
      if (found < length) {
        nodes[found] = child;
      }
      found++;
    } while (ts_tree_cursor_goto_next_sibling(&cursor));
  }
  ts_tree_cursor_delete(&cursor);
  return found;
}
