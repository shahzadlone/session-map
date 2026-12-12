//go:build vivehost

// This c-archive supplies Session Map's Go effects to the native executable.
// Its entry is native/entry/main.c, not Go main.
package main

import _ "github.com/shahzadlone/session-map/internal/sessionmap"

func main() {}
