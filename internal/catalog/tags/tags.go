// Package tags is the catalogue of struct field tags that name a field's wire name: the tag key each codec reads.
// The mapstructure tag of the old rules is not stated: no source of it was read and no wire format names it.
package tags

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the wire-name tag catalogue package.
var Package = &c.Package{ID: 29, Name: "tags", Tags: []c.TagRule{
	{Key: "json", Format: model.FormatJSON, Role: model.TagName, Source: "encoding/json@go1.25.7 src/encoding/json/encode.go:1162: tag := sf.Tag.Get(\"json\"), the name before the first comma"},
	{Key: "yaml", Format: model.FormatYAML, Role: model.TagName, Source: "gopkg.in/yaml.v3@v3.0.1 yaml.go:548: tag := field.Tag.Get(\"yaml\")"},
	{Key: "toml", Format: model.FormatTOML, Role: model.TagName, Source: "github.com/pelletier/go-toml/v2@v2.2.2 marshaler.go:452: tag := fieldType.Tag.Get(\"toml\")"},
	{Key: "form", Format: model.FormatForm, Role: model.TagName, Source: "github.com/gin-gonic/gin@v1.10.0 binding/form_mapping.go:35: mapFormByTag(ptr, form, \"form\")"},
	{Key: "query", Format: model.FormatQuery, Role: model.TagName, Source: "github.com/labstack/echo/v4@v4.11.4 bind.go:48: b.bindData(i, c.QueryParams(), \"query\")"},
}}
