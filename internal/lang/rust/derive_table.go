package rust

import (
	"strconv"
	"strings"
)

// Third-party derives (R15): a proc macro cannot run, so for the derive macros of the catalogue's
// crates the impls each produces are stated here as declarations — the trait impl and its required items' signatures,
// without bodies (generated code the index does not have). It lives in the language package, beside the shapes,
// because it is a type-level shape of a crate (which impls exist and their signatures), read at
// translation time as the stubs are; the catalogue (kind 2) states behaviour, which these declarations leave Open.
// Keyed by the identity of the crate the derive is named through (the facade crate or its derive crate) and the
// derive's name.
var deriveTable = map[[2]string]func(g *derGen) string{
	{"serde", "Serialize"}:   serdeSerialize,
	{"serde", "Deserialize"}: serdeDeserialize,
	// serde_derive's macros produce the same impls (of serde's traits)
	{"serde_derive", "Serialize"}:   serdeSerialize,
	{"serde_derive", "Deserialize"}: serdeDeserialize,
	{"thiserror", "Error"}:          thiserrorError,
	{"clap", "Parser"}:              clapParser,
	{"clap", "Args"}:                clapArgs,
	{"clap", "Subcommand"}:          clapSubcommand,
	{"clap", "ValueEnum"}:           clapValueEnum,
}

func serdeSerialize(g *derGen) string {
	return g.implExtra(nil, "::serde::Serialize", "::serde::Serialize",
		"fn serialize<__S>(&self, __serializer: __S) -> ::core::result::Result<__S::Ok, __S::Error> where __S: ::serde::Serializer;")
}

func serdeDeserialize(g *derGen) string {
	return g.implExtra([]string{"'de"}, "::serde::Deserialize<'de>", "::serde::Deserialize<'de>",
		"fn deserialize<__D>(__deserializer: __D) -> ::core::result::Result<Self, __D::Error> where __D: ::serde::Deserializer<'de>;")
}

// thiserrorError: thiserror's Error derive implements std's Error and, from the #[error(…)] attributes, Display.
func thiserrorError(g *derGen) string {
	return g.implExtra(nil, "", "::std::error::Error", "") +
		g.implExtra(nil, "", "::core::fmt::Display", "fn fmt(&self, __formatter: &mut ::core::fmt::Formatter) -> ::core::fmt::Result;")
}

// clap's Parser derive implements Parser, CommandFactory, FromArgMatches and Args.
func clapParser(g *derGen) string {
	return g.implExtra(nil, "", "::clap::Parser", "") +
		g.implExtra(nil, "", "::clap::CommandFactory", "fn command() -> ::clap::Command; fn command_for_update() -> ::clap::Command;") +
		clapFromArgMatches(g) + clapArgs(g)
}

func clapFromArgMatches(g *derGen) string {
	return g.implExtra(nil, "", "::clap::FromArgMatches",
		"fn from_arg_matches(__m: &::clap::ArgMatches) -> ::core::result::Result<Self, ::clap::Error>; "+
			"fn update_from_arg_matches(&mut self, __m: &::clap::ArgMatches) -> ::core::result::Result<(), ::clap::Error>;")
}

func clapArgs(g *derGen) string {
	return g.implExtra(nil, "", "::clap::Args",
		clapAugment("augment_args", clapValueParsers(g.d.shape.fields))+
			" fn augment_args_for_update(__cmd: ::clap::Command) -> ::clap::Command;")
}

// clap's Subcommand derive implements FromArgMatches and Subcommand.
func clapSubcommand(g *derGen) string {
	var parsers []clapParserRef
	for _, v := range g.d.variants {
		parsers = append(parsers, clapValueParsers(v.shape.fields)...)
	}
	return clapFromArgMatches(g) + g.implExtra(nil, "", "::clap::Subcommand",
		clapAugment("augment_subcommands", parsers)+
			" fn augment_subcommands_for_update(__cmd: ::clap::Command) -> ::clap::Command; fn has_subcommand(__name: &str) -> bool;")
}

// clapParserRef is a function a field's clap attribute names as its argument's parser: the field (the argument's
// id) and the function's path as written.
type clapParserRef struct{ field, path string }

// clapValueParsers are the parser functions the fields' clap attributes name: clap 4's #[arg(value_parser = f)] or
// #[arg(value_parser(f))] (also under #[clap(…)]), clap 3's #[clap(parse(try_from_str = f))] and its from_str,
// try_from_os_str and from_os_str forms. Only a path is a function named: an expression (value_parser!(u16), a
// builder call) is not read.
func clapValueParsers(fields []field) []clapParserRef {
	var out []clapParserRef
	for _, f := range fields {
		for _, a := range f.attrs {
			if len(a) != 2 || (a[0].text != "arg" && a[0].text != "clap") || a[1].kind != tkGroup || a[1].text != "(" {
				continue
			}
			for _, p := range clapAttrPaths(a[1].kids) {
				out = append(out, clapParserRef{field: f.name, path: p})
			}
		}
	}
	return out
}

// clapAttrPaths are the parser paths of one clap attribute's arguments.
func clapAttrPaths(args []tt) []string {
	var out []string
	for _, part := range splitAngles(args) {
		if len(part) < 2 || part[0].kind != tkIdent {
			continue
		}
		switch {
		case part[0].text == "value_parser" && part[1].text == "=":
			if p, ok := plainPath(part[2:]); ok {
				out = append(out, p)
			}
		case part[0].text == "value_parser" && len(part) == 2 && part[1].kind == tkGroup && part[1].text == "(":
			if p, ok := plainPath(part[1].kids); ok {
				out = append(out, p)
			}
		case part[0].text == "parse" && len(part) == 2 && part[1].kind == tkGroup && part[1].text == "(":
			inner := part[1].kids
			if len(inner) > 2 && inner[1].text == "=" && clap3Parsers[inner[0].text] {
				if p, ok := plainPath(inner[2:]); ok {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// clap3Parsers are clap 3's parse(…) kinds whose function parses one value.
var clap3Parsers = map[string]bool{"try_from_str": true, "from_str": true, "try_from_os_str": true, "from_os_str": true}

// plainPath is ts as a path (identifiers joined by ::, a leading :: allowed), false for anything else.
func plainPath(ts []tt) (string, bool) {
	if len(ts) == 0 {
		return "", false
	}
	var b strings.Builder
	ident := false
	for _, t := range ts {
		switch {
		case t.kind == tkIdent && !ident:
			ident = true
		case t.kind == tkPunct && t.text == "::" && (ident || b.Len() == 0):
			ident = false
		default:
			return "", false
		}
		b.WriteString(t.text)
	}
	return b.String(), ident
}

// clapAugment is the derive's augment method name: without parsers its signature (the generated body the index
// does not have, Open GeneratedCodeAbsent at a call); with them a body stating what of it the fields' attributes
// say — each parser function passed to its argument's clap::Arg::value_parser, which the Command calls on parsing —
// after the rest of the generated body, an unexpanded macro of clap (Open UnexpandedMacro).
func clapAugment(name string, parsers []clapParserRef) string {
	if len(parsers) == 0 {
		return "fn " + name + "(__cmd: ::clap::Command) -> ::clap::Command;"
	}
	var b strings.Builder
	b.WriteString("fn " + name + "(__cmd: ::clap::Command) -> ::clap::Command { ::clap::" + name + "!(__cmd)")
	for _, p := range parsers {
		b.WriteString(".arg(::clap::Arg::new(" + strconv.Quote(p.field) + ").value_parser(" + p.path + "))")
	}
	b.WriteString(" }")
	return b.String()
}

func clapValueEnum(g *derGen) string {
	return g.implExtra(nil, "", "::clap::ValueEnum",
		"fn value_variants<'a>() -> &'a [Self]; fn to_possible_value(&self) -> ::core::option::Option<::clap::builder::PossibleValue>;")
}

// implExtra is impl with leading extra generic parameters (serde's 'de).
func (g *derGen) implExtra(extra []string, bound, trait, body string) string {
	s := g.impl(bound, trait, body)
	if len(extra) == 0 {
		return s
	}
	const head = "#[automatically_derived] impl"
	rest := strings.TrimPrefix(s, head)
	if strings.HasPrefix(rest, "<") {
		return head + "<" + strings.Join(extra, ", ") + ", " + rest[1:]
	}
	return head + "<" + strings.Join(extra, ", ") + ">" + rest
}
