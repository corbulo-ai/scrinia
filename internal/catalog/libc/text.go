package libc

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// textual are the functions that put a text together, take one apart and read a number out of one: what outside text comes to a path or a
// command by. A format is a fixed form, and the arguments after it are values put into it.
func textual() []c.Entry {
	format := func(at uint8) says { return operand(model.EffectFormat, at) }
	digits := func(e *c.Entry) { goes(c.Res(0), 0)(e); e.Summary.NResults, e.Summary.Complete = 1, true }
	var all []c.Entry
	for _, es := range [][]c.Entry{
		// they give the length of the text
		of("snprintf", 4, isoIO, format(2), goes(under(0), 2, 3), more, status),
		of("vsnprintf", 4, isoIO, format(2), goes(under(0), 2, 3), status, partial),
		of("sprintf", 3, isoIO, format(1), goes(under(0), 1, 2), more, status),
		of("vsprintf", 3, isoIO, format(1), goes(under(0), 1, 2), status, partial),
		of("asprintf", 3, linux, format(1), more, status, partial), // the text is behind the pointer its first argument points at
		of("vasprintf", 3, linux, format(1), status, partial),
		of("sscanf", 3, isoIO, goes(under(2), 0), more, status),

		of("stpcpy", 2, posix, goes(under(0), 1), within(0)),
		of("stpncpy", 3, posix, goes(under(0), 1), within(0)),
		of("strlcpy strlcat", 3, linux, goes(under(0), 1), status),
		of("mempcpy", 3, linux, goes(under(0), 1), within(0)),
		of("memccpy", 4, posix, goes(under(0), 1), within(0)),
		of("bcopy", 3, posix, goes(under(1), 0), nothing),

		of("strchr strrchr strchrnul index rindex strstr strcasestr strpbrk", 2, isoStr, within(0)),
		of("memchr memrchr rawmemchr", 3, isoStr, within(0)),
		of("memmem", 4, linux, within(0)),
		of("strtok", 2, isoStr, within(0), partial), // with NULL it goes on in the text of the call before
		of("strtok_r", 3, posix, within(0), partial),
		of("basename dirname", 1, posix, within(0)),

		of("atoi atol atoll atof", 1, isoStr, digits),
		of("strtol strtoul strtoll strtoull strtoimax strtoumax", 3, isoStr, digits, partial), // and where the number ends
		of("strtod strtof strtold", 2, isoStr, digits, partial),
	} {
		all = append(all, es...)
	}
	return all
}
