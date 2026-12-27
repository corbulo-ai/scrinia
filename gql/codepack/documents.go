package codepack

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
)

//go:embed documents/site.graphql
var siteDocument string

//go:embed documents/function.graphql
var functionDocument string

// SiteDocument is the document of the package of one line: place is a graph path and a line, "store/store.go:22".
func SiteDocument(place string) (string, error) {
	file, line, ok := splitPlace(place)
	if !ok || line < 1 {
		return "", fmt.Errorf("codepack: %q is no place: want file:line", place)
	}
	return strings.NewReplacer(`"__PLACE__"`, strconv.Quote(fmt.Sprintf("%s:%d", file, line)), `"__FILE__"`, strconv.Quote(file)).Replace(siteDocument), nil
}

// FunctionDocument is the document of the package of one function, named as function(name:) takes it.
func FunctionDocument(name string) string {
	return strings.ReplaceAll(functionDocument, `"__NAME__"`, strconv.Quote(name))
}
