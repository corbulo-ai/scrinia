package imports

// walked are the methods that Go's standard library, and what is made like it, calls on a value that it finds inside another by reflection:
// fmt prints a struct with its fields, encoding/json and its like write and read them, log/slog and errors look into what they are given.
var walked = map[string]bool{"String": true, "GoString": true, "Format": true, "Error": true, "LogValue": true, "Unwrap": true, "Is": true, "As": true,
	"MarshalJSON": true, "UnmarshalJSON": true, "MarshalJSONTo": true, "UnmarshalJSONFrom": true, "MarshalText": true, "UnmarshalText": true, "AppendText": true,
	"MarshalBinary": true, "UnmarshalBinary": true, "AppendBinary": true, "MarshalXML": true, "UnmarshalXML": true, "MarshalXMLAttr": true, "UnmarshalXMLAttr": true,
	"MarshalYAML": true, "UnmarshalYAML": true, "MarshalTOML": true, "UnmarshalTOML": true, "MarshalBSON": true, "UnmarshalBSON": true,
	"GobEncode": true, "GobDecode": true, "Scan": true, "Value": true, "IsZero": true, "Set": true}

// Walked reports whether a library calls a method of that name on a value that it was not handed itself, but found inside one. Another method
// it calls only on what it is handed.
func Walked(name string) bool { return walked[name] }
