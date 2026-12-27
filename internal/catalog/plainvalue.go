package catalog

import (
	"regexp"
	"strconv"
	"strings"
)

// plainNumber is a number of the core schema of YAML 1.2, whole numbers in other bases apart.
var plainNumber = regexp.MustCompile(`^[-+]?(\.\d+|\d+(\.\d*)?)([eE][-+]?\d+)?$`)

// PlainValue is what a tool that reads a plain YAML scalar as a value of its type, and then takes that for a text, has for text: 1.10 is the number
// 1.1, 0123456 is 123456, True is true. A scalar in quotes, or in a block, is its text.
func PlainValue(text string) string {
	switch text {
	case "True", "TRUE":
		return "true"
	case "False", "FALSE":
		return "false"
	}
	for prefix, base := range map[string]int{"0x": 16, "0o": 8} {
		if digits, is := strings.CutPrefix(text, prefix); is {
			if n, err := strconv.ParseInt(digits, base, 32); err == nil && digits[0] != '-' && digits[0] != '+' {
				return strconv.FormatInt(n, 10)
			}
		}
	}
	if !plainNumber.MatchString(text) {
		return text
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return text // out of range: the tool refuses the file
	}
	return strconv.FormatFloat(n, 'G', numberDigits, 64)
}

// numberDigits is how many digits such a tool writes a number with (.NET's G15, actions/runner NumberToken.cs).
const numberDigits = 15
