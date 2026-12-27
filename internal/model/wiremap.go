package model

// WireFormat is an encoding a field is mapped to (primitive W13).
type WireFormat uint8

// Wire formats.
const (
	FormatInvalid  WireFormat = iota // zero value; never stored
	FormatJSON                       // JSON object member
	FormatXML                        // XML element or attribute
	FormatYAML                       // YAML mapping key
	FormatTOML                       // TOML key
	FormatForm                       // form field
	FormatQuery                      // query parameter
	FormatHeader                     // header
	FormatProtobuf                   // protocol buffer field number
	FormatDatabase                   // database column
)

// WireFlags are binding constraints of a wire mapping.
type WireFlags uint8

// Wire flags.
const (
	WireOmitEmpty WireFlags = 1 << iota // omitted when empty
	WireIgnored                         // never encoded or decoded
	WireRequired                        // decoding fails without it
	WireInline                          // its members are encoded at the parent's level
	WireAsString                        // a number encoded as a string
)

// WireMaps is a table of field-to-wire-name mappings (primitive W13).
type WireMaps struct {
	Field  []Ref        // the field declaration
	Format []WireFormat // format
	Key    []StrIx      // wire name or number as text
	Flags  []WireFlags  // constraints
	Rule   []RuleRef    // catalogue rule
	Prov   []Provenance // evidence
}

// TagRole is what a struct field tag under a catalogue tag key says of its field.
type TagRole uint8

// Tag roles.
const (
	TagRoleInvalid TagRole = iota // zero value; never stored
	TagName                       // the name the field binds: a wire name, a configuration key
	TagDefault                    // a literal default for the field
	TagPrefix                     // a prefix of the keys of the fields below this field
)

// ConfigSource is where a configuration value comes from (primitive W14).
type ConfigSource uint8

// Configuration sources.
const (
	ConfigInvalid ConfigSource = iota // zero value; never stored
	ConfigEnv                         // an environment variable
	ConfigFlag                        // a command-line flag
	ConfigFile                        // a configuration file key
)

// ConfigBinds is a table of configuration keys bound to fields or values (primitive W14).
type ConfigBinds struct {
	Key    []StrIx        // the key
	Target []Ref          // the field declaration or value's defining op
	Source []ConfigSource // where it comes from
	Rule   []RuleRef      // catalogue rule
	Prov   []Provenance   // evidence
}
