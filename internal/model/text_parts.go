package model

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// FormatRole reports whether r is the role of a format string: EffectFormat (Go's fmt verbs) or EffectFormatBraces
// (std::fmt's placeholders).
func FormatRole(r EffectRole) bool { return r == EffectFormat || r == EffectFormatBraces }

// FormatPieces splits a format string, in the syntax its role states, into the constant fragments around its value
// parts: pieces[i] precedes value part i and the last piece follows the last value part, so a format with n value
// parts has n+1 pieces ("%s/orders/%d" and "{}/orders/{}" → "", "/orders/", ""). It is the one rule by which derive
// states the place of a format call's arguments (AcrossLibrary.Part) and by which a reader writes the constant
// fragments of the text. ok is false — no argument's place is stated — when a value part is not plain (printfPieces,
// braceFormat) or role is no format role (FormatRole).
func FormatPieces(role EffectRole, format string) (pieces []string, ok bool) {
	if role == EffectFormat {
		return printfPieces(format)
	}
	if role == EffectFormatBraces {
		pieces, _, ok = braceFormat(format)
		return pieces, ok
	}
	return nil, false
}

// formatStops are, per format role, the characters a value part's syntax starts at.
var formatStops = map[EffectRole]string{EffectFormat: "%", EffectFormatBraces: "{}"}

// FormatLead is the constant text every string a format of role makes starts with: the format up to its first
// value part, read conservatively — up to its first '%' (a "%%" only ends it sooner) for EffectFormat, its first
// '{' or '}' for EffectFormatBraces. ok is false for a role that is no format role.
func FormatLead(role EffectRole, format string) (lead string, ok bool) {
	stops, ok := formatStops[role]
	if !ok {
		return "", false
	}
	if i := strings.IndexAny(format, stops); i >= 0 {
		return format[:i], true
	}
	return format, true
}

// BraceArguments are the arguments the placeholders of a std::fmt format name, in order, as written: "" for a
// placeholder naming none ({}, {:?}: the next positional argument), the digits of an index ({0}), or a name ({name}:
// a named argument, else the variable of that name in scope). ok is as FormatPieces's for EffectFormatBraces: the
// same parse, so a translator that orders a call's operands by it states exactly the places FormatPieces reads.
func BraceArguments(format string) (args []string, ok bool) {
	_, args, ok = braceFormat(format)
	return args, ok
}

// printfPieces splits a Go fmt format at its verbs. ok is false when a verb is not plain: an explicit argument index
// (%[2]d), a width or precision taken from an argument (*), or a verb other than v s d q x X t f g e c b o O U p T
// after optional flags, width and precision. "%%" is the constant "%".
func printfPieces(format string) (pieces []string, ok bool) {
	var cur strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			cur.WriteByte(format[i])
			continue
		}
		i++
		if i < len(format) && format[i] == '%' {
			cur.WriteByte('%')
			continue
		}
		for i < len(format) && strings.IndexByte("+-# 0", format[i]) >= 0 {
			i++
		}
		for i < len(format) && strings.IndexByte("0123456789.", format[i]) >= 0 {
			i++
		}
		if i >= len(format) || strings.IndexByte("vsdqxXtfgecboOUpT", format[i]) < 0 {
			return nil, false // '[', '*', an unknown verb or a format ending in '%'
		}
		pieces = append(pieces, cur.String())
		cur.Reset()
	}
	return append(pieces, cur.String()), true
}

// braceFormat splits a std::fmt format (the Rust Standard Library, std::fmt "Syntax": format := text [ '{' [argument]
// [':' format_spec] [ws] '}' text ]*) at its placeholders, with each placeholder's argument as written (trimmed of
// whitespace). "{{" and "}}" are the constants "{" and "}". ok is false when a placeholder is not plain — its spec
// takes a width or precision from an argument (name$, 0$, .*), which is an argument of the call that is no part of
// the text — or the format is not well formed (an unmatched brace, an argument that is neither an index nor a name).
func braceFormat(format string) (pieces, args []string, ok bool) {
	var cur strings.Builder
	for i := 0; i < len(format); i++ {
		c := format[i]
		switch {
		case (c == '{' || c == '}') && i+1 < len(format) && format[i+1] == c:
			cur.WriteByte(c)
			i++
		case c == '}':
			return nil, nil, false // an unmatched '}'
		case c == '{':
			j := strings.IndexByte(format[i+1:], '}')
			if j < 0 {
				return nil, nil, false // an unclosed placeholder
			}
			arg, spec, _ := strings.Cut(format[i+1:i+1+j], ":")
			arg = strings.TrimSpace(arg)
			if !braceArgument(arg) || strings.ContainsAny(braceSpecAfterFill(spec), "$*") {
				return nil, nil, false
			}
			pieces, args = append(pieces, cur.String()), append(args, arg)
			cur.Reset()
			i += j + 1
		default:
			cur.WriteByte(c)
		}
	}
	return append(pieces, cur.String()), args, true
}

// braceArgument reports whether a placeholder's argument is well formed: none, an index (digits) or a name (an
// identifier).
func braceArgument(arg string) bool {
	if arg == "" {
		return true
	}
	digits := FormatIndex(arg)
	for _, r := range arg {
		isDigit := strings.ContainsRune(asciiDigits, r)
		isName := r == '_' || unicode.IsLetter(r)
		if digits && !isDigit || !digits && !isDigit && !isName {
			return false
		}
	}
	return true
}

const asciiDigits = "0123456789"

// FormatIndex reports whether a placeholder's argument (BraceArguments) is an index: it starts with a digit.
func FormatIndex(arg string) bool { return arg != "" && strings.IndexByte(asciiDigits, arg[0]) >= 0 }

// braceSpecAfterFill is a format spec without its leading fill and alignment ([[fill]align]: a fill is any
// character, so a '$' or '*' there is text, not a parameter).
func braceSpecAfterFill(spec string) string {
	if spec == "" {
		return spec
	}
	_, n := utf8.DecodeRuneInString(spec)
	if n < len(spec) && strings.IndexByte("<^>", spec[n]) >= 0 {
		return spec[n+1:]
	}
	if strings.IndexByte("<^>", spec[0]) >= 0 {
		return spec[1:]
	}
	return spec
}
