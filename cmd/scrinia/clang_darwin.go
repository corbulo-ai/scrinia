package main

// clangPackages is the package clang 14 and its development headers come in.
const clangPackages = "brew install llvm@14"

// clangPrograms are the names and places clang 14 is looked for under. Homebrew keeps it off PATH: the second is its place.
var clangPrograms = []string{"clang-14", "/opt/homebrew/opt/llvm@14/bin/clang"}
