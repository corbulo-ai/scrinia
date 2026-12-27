// Package discover takes stock of a checkout: one pass over a file source (a tree walk or an explicit list), every
// file counted with its language, class, hints and, when it is not indexed, the reason. It is language-neutral:
// languages claim and classify their files through the lang interface.
package discover
