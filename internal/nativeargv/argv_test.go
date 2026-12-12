package nativeargv

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"reflect"
	"slices"
	"testing"
)

func TestParseCommand(t *testing.T) {
	tests := []struct {
		args       []string
		path, verb string
		rest       []string
	}{
		{nil, "", "tui", nil},
		{[]string{"--"}, "", "tui", []string{}},
		{[]string{"-map", "--help"}, "--help", "tui", []string{}},
		{[]string{"--map", "--", "list", "--json"}, "--", "list", []string{"--json"}},
		{[]string{"--map=", "init"}, "", "init", []string{}},
		{[]string{"--map=x", "-map= \t~/a==* $PWD\n", "open", " --help "}, " \t~/a==* $PWD\n", "open", []string{" --help "}},
		{[]string{"--", "-h"}, "", "-h", []string{}},
		{[]string{"--", "--map=value"}, "", "--map=value", []string{}},
		{[]string{"list", "-map", "not-global"}, "", "list", []string{"-map", "not-global"}},
		{[]string{"help", "--map=x"}, "", "help", []string{"--map=x"}},
		{[]string{"--", "--help", "x"}, "", "--help", []string{"x"}},
		{[]string{""}, "", "", []string{}},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%q", tt.args), func(t *testing.T) {
			path, verb, rest, err := ParseCommand(tt.args)
			if err != nil || path != tt.path || verb != tt.verb || !reflect.DeepEqual(rest, tt.rest) {
				t.Fatalf("got (%q, %q, %#v, %v); want (%q, %q, %#v, nil)", path, verb, rest, err, tt.path, tt.verb, tt.rest)
			}
		})
	}
	for _, argv := range [][]string{{"help"}, {"-h"}, {"-help"}, {"--help"}, {"-h=false"}, {"--help", "list"}, {"--map", "a", "help"}, {"--", "help"}, {"--", "--help"}} {
		if _, _, _, err := ParseCommand(argv); err != flag.ErrHelp {
			t.Errorf("ParseCommand(%q): got %v, want flag.ErrHelp", argv, err)
		}
	}
	for _, tt := range []struct {
		argv []string
		msg  string
	}{
		{[]string{"--map"}, "flag needs an argument: -map"},
		{[]string{"---map"}, "bad flag syntax: ---map"},
		{[]string{"--maps=x"}, "flag provided but not defined: -maps"},
	} {
		if _, _, _, err := ParseCommand(tt.argv); err == nil || err.Error() != tt.msg {
			t.Errorf("ParseCommand(%q): got %v, want %q", tt.argv, err, tt.msg)
		}
	}
}

// The supported flag surface matches ContinueOnError with discarded usage,
// including residual argv and partial variable updates on failure.
type options interface {
	String(string, string, string) *string
	StringVar(*string, string, string, string)
	Bool(string, bool, string) *bool
	BoolVar(*bool, string, bool, string)
	Parse([]string) error
	Arg(int) string
	Args() []string
	NArg() int
}

type snapshot struct {
	path, other      string
	apply, clear     bool
	err              string
	help             bool
	n                int
	args, indexed    []string
}

func observe(f options, argv []string) snapshot {
	var s snapshot
	p := f.String("x", "default", "file path")
	c := f.Bool("clear", true, "remove")
	f.StringVar(&s.other, "x\x00y", "!", "second path")
	f.BoolVar(&s.apply, "apply", false, "write")
	if err := f.Parse(argv); err != nil {
		s.err, s.help = err.Error(), errors.Is(err, flag.ErrHelp)
	}
	s.path, s.clear, s.n, s.args = *p, *c, f.NArg(), f.Args()
	for i := -1; i <= s.n; i++ {
		s.indexed = append(s.indexed, f.Arg(i))
	}
	return s
}

func TestFlagSetParity(t *testing.T) {
	cases := [][]string{
		nil, {}, {""}, {"-"}, {"--", "--clear"}, {"pos", "-apply"},
		{"--x", ""}, {"--x="}, {"--x=a=b"}, {"--x", "--"}, {"-x", "--help"},
		{"--x", "\xff\x00\n", "--x\x00y", " ~\t$* ", "pos"}, {" -x"},
		{"-apply", "false", "-clear=false"}, {"-clear", "--apply", "--clear=0"},
		{"--x=first", "-x", "second", "--", "--x"},
		{"--help=z", "tail"}, {"-h", "tail"}, {"-X=z", "tail"}, {"-app"},
		{"--x", "-apply", "-x"}, {"--clear=maybe", "next"}, {"--apply=", "next"},
		{"--x=first", "---help", "tail"}, {"---"}, {"-=x", "tail"}, {"--=x"},
	}
	for _, b := range []string{"1", "t", "T", "TRUE", "true", "True", "0", "f", "F", "FALSE", "false", "False", "TrUe", " true ", "yes", "\x00"} {
		cases = append(cases, []string{"-clear=" + b, "--apply=" + b, "rest"})
	}
	for _, argv := range cases {
		t.Run(fmt.Sprintf("%q", argv), func(t *testing.T) {
			ref := flag.NewFlagSet("test", flag.ContinueOnError)
			ref.SetOutput(io.Discard)
			want := observe(ref, argv)
			copy := slices.Clone(argv)
			got := observe(NewFlagSet("test"), argv)
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(argv, copy) {
				t.Fatalf("argv %q: got %+v; want %+v; input before %q", argv, got, want, copy)
			}
		})
	}
}

func TestFlagSetDeclaredHelpAndRepeatedParse(t *testing.T) {
	f := NewFlagSet("options")
	help := f.String("help", "default", "ordinary value when declared")
	if err := f.Parse([]string{"--help", "-h", "--"}); err != nil || *help != "-h" || f.NArg() != 0 {
		t.Fatalf("declared help: value %q, remaining %q, error %v", *help, f.Args(), err)
	}
	if err := f.Parse([]string{"first", "--help"}); err != nil || *help != "-h" || !slices.Equal(f.Args(), []string{"first", "--help"}) {
		t.Fatalf("second parse: value %q, remaining %q, error %v", *help, f.Args(), err)
	}
}
