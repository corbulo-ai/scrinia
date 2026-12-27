package clangemit

// linkFlags are what the system's linker needs beside -shared to leave clang's own functions to the clang that loads the
// plugin: nothing.
var linkFlags []string
