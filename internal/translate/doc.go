// Package translate is the language-neutral side of translation: the body and file builders language rows emit
// through (interning, blocks, loops, labels, short-circuit joins, not-modeled and unresolved records), the
// construct-row type, and the canonical printer fixtures and -explain share. Language packages use only the
// helper API (helper*.go); they never see another language, and translate never sees a syntax tree.
package translate
