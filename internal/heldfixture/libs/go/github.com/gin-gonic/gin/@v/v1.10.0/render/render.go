// Declarations of github.com/gin-gonic/gin/render at v1.10.0 (declarations only, no body).

package render

import (
	p1 "html/template"
	p2 "io"
	p0 "net/http"
)

type AsciiJSON struct{ Data any }

func (AsciiJSON) Render(w p0.ResponseWriter) (err error)
func (AsciiJSON) WriteContentType(w p0.ResponseWriter)

type Data struct {
	ContentType string
	Data        []byte
}

func (Data) Render(w p0.ResponseWriter) (err error)
func (Data) WriteContentType(w p0.ResponseWriter)

type Delims struct {
	Left  string
	Right string
}
type HTML struct {
	Template *p1.Template
	Name     string
	Data     any
}

func (HTML) Render(w p0.ResponseWriter) error
func (HTML) WriteContentType(w p0.ResponseWriter)

type HTMLDebug struct {
	Files   []string
	Glob    string
	Delims  Delims
	FuncMap p1.FuncMap
}

func (HTMLDebug) Instance(name string, data any) Render
func (HTMLDebug) loadTemplate() *p1.Template

type HTMLProduction struct {
	Template *p1.Template
	Delims   Delims
}

func (HTMLProduction) Instance(name string, data any) Render

type HTMLRender interface{ Instance(string, any) Render }
type IndentedJSON struct{ Data any }

func (IndentedJSON) Render(w p0.ResponseWriter) error
func (IndentedJSON) WriteContentType(w p0.ResponseWriter)

type JSON struct{ Data any }

func (JSON) Render(w p0.ResponseWriter) error
func (JSON) WriteContentType(w p0.ResponseWriter)

type JsonpJSON struct {
	Callback string
	Data     any
}

func (JsonpJSON) Render(w p0.ResponseWriter) (err error)
func (JsonpJSON) WriteContentType(w p0.ResponseWriter)

type MsgPack struct{ Data any }

func (MsgPack) WriteContentType(w p0.ResponseWriter)
func (MsgPack) Render(w p0.ResponseWriter) error

type ProtoBuf struct{ Data any }

func (ProtoBuf) Render(w p0.ResponseWriter) error
func (ProtoBuf) WriteContentType(w p0.ResponseWriter)

type PureJSON struct{ Data any }

func (PureJSON) Render(w p0.ResponseWriter) error
func (PureJSON) WriteContentType(w p0.ResponseWriter)

type Reader struct {
	ContentType   string
	ContentLength int64
	Reader        p2.Reader
	Headers       map[string]string
}

func (Reader) Render(w p0.ResponseWriter) (err error)
func (Reader) WriteContentType(w p0.ResponseWriter)
func (Reader) writeHeaders(w p0.ResponseWriter, headers map[string]string)

type Redirect struct {
	Code     int
	Request  *p0.Request
	Location string
}

func (Redirect) Render(w p0.ResponseWriter) error
func (Redirect) WriteContentType(p0.ResponseWriter)

type Render interface {
	Render(p0.ResponseWriter) error
	WriteContentType(w p0.ResponseWriter)
}
type SecureJSON struct {
	Prefix string
	Data   any
}

func (SecureJSON) Render(w p0.ResponseWriter) error
func (SecureJSON) WriteContentType(w p0.ResponseWriter)

type String struct {
	Format string
	Data   []any
}

func (String) Render(w p0.ResponseWriter) error
func (String) WriteContentType(w p0.ResponseWriter)

type TOML struct{ Data any }

func (TOML) Render(w p0.ResponseWriter) error
func (TOML) WriteContentType(w p0.ResponseWriter)

var TOMLContentType []string

func WriteJSON(w p0.ResponseWriter, obj any) error
func WriteMsgPack(w p0.ResponseWriter, obj any) error
func WriteString(w p0.ResponseWriter, format string, data []any) (err error)

type XML struct{ Data any }

func (XML) Render(w p0.ResponseWriter) error
func (XML) WriteContentType(w p0.ResponseWriter)

type YAML struct{ Data any }

func (YAML) Render(w p0.ResponseWriter) error
func (YAML) WriteContentType(w p0.ResponseWriter)
