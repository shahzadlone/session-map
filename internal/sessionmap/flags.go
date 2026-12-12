package sessionmap

import "github.com/shahzadlone/session-map/internal/nativeargv"

func flags(name string) *nativeargv.FlagSet { return nativeargv.NewFlagSet(name) }
