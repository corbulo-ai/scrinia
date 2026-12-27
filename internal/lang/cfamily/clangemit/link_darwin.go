package clangemit

// linkFlags are what the system's linker needs beside -shared to leave clang's own functions to the clang that loads the
// plugin: macOS's refuses undefined symbols unless it is told to look them up at load.
var linkFlags = []string{"-Wl,-undefined,dynamic_lookup"}
