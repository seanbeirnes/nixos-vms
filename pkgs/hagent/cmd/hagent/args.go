package main

import (
	"fmt"
	"strings"
)

// usageError is a malformed command line; hagent prints why plus the command's usage and exits 2.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error {
	return usageError{fmt.Sprintf(format, args...)}
}

// options maps each option a command accepts to whether it takes a value.
type options map[string]bool

// parsed is a command line split into options and the words left over, in order.
type parsed struct {
	opts  map[string]string
	words []string
}

// parseArgs splits args into options and words, which may come in any order. "--opt value" and
// "--opt=value" both work, and "--" ends the options.
func parseArgs(args []string, accepted options) (parsed, error) {
	p := parsed{opts: map[string]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			p.words = append(p.words, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "--") {
			p.words = append(p.words, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		takesValue, ok := accepted[name]
		switch {
		case !ok:
			return p, usagef("unknown option %s", name)
		case !takesValue && hasValue:
			return p, usagef("%s takes no value", name)
		case takesValue && !hasValue:
			if i+1 >= len(args) {
				return p, usagef("%s needs a value", name)
			}
			i++
			value = args[i]
		case !takesValue:
			value = "true"
		}
		if value == "" && takesValue {
			return p, usagef("%s needs a value", name)
		}
		p.opts[name] = value
	}
	return p, nil
}

// has reports whether a flag was given.
func (p parsed) has(name string) bool {
	_, ok := p.opts[name]
	return ok
}
