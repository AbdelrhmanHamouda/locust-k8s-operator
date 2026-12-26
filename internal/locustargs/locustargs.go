/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package locustargs reads and changes the command line of Locust.
package locustargs

import (
	"errors"
	"slices"
	"strings"
	"unicode"
)

const (
	// FlagMasterBindPort sets the port on which the master listens for workers.
	FlagMasterBindPort = "--master-bind-port"

	flagFile      = "-f"
	endOfOptions  = "--"
	stdinFile     = "-"
	fileSeparator = ","
)

// option is an option of Locust that has a value.
type option struct {
	short string // "" if there is none
	long  string
	// Locust accepts an option by any unique start of its name
	shortest string
}

var (
	// --logfile and --loglevel start with "--lo" too
	optionFile = option{short: flagFile, long: "--locustfile", shortest: "--loc"}
	// --master-bind-host starts with "--master-bind-" too
	optionMasterBindPort = option{long: FlagMasterBindPort, shortest: "--master-bind-p"}
)

// Reasons why the locustfile argument cannot be used.
var (
	ErrNoLocustfile    = errors.New("there is no -f or --locustfile argument")
	ErrNoValue         = errors.New("the -f or --locustfile argument has no value")
	ErrFetchFromMaster = errors.New("\"-f -\" only works on a worker, which gets the file from the master")
)

// Split splits a command into arguments at whitespace. A single or double
// quote at the start of an argument, or directly after a '=', keeps the text up
// to the matching quote together, and both quotes are removed. Any other quote
// is an ordinary character, so don't and {"user":"a"} stay as they are. Nothing
// else is special, not even a backslash or '#', so this is not a shell parser.
// If a quote is never closed, it is taken literally and the command is split at
// whitespace only.
func Split(command string) []string {
	args := []string{}
	var arg strings.Builder
	inArg := false   // true once the current argument started, even if it is empty
	quote := rune(0) // the open quote character, or 0
	prev := rune(0)

	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			arg.WriteRune(r)
		case (r == '"' || r == '\'') && (!inArg || prev == '='):
			quote = r
			inArg = true
		case unicode.IsSpace(r):
			if inArg {
				args = append(args, arg.String())
				arg.Reset()
				inArg = false
			}
		default:
			arg.WriteRune(r)
			inArg = true
		}
		prev = r
	}

	if quote != 0 {
		return strings.Fields(command)
	}
	if inArg {
		args = append(args, arg.String())
	}
	return args
}

// foundArg is the place of an option on the command line.
type foundArg struct {
	index, length int
	value         string
}

// findLast returns the last use of an option, which is the one that counts, or nil
// if there is none. It returns false if a use has no value. It follows the rules
// of Python's argparse.
func (o option) findLast(args []string) (*foundArg, bool) {
	var found *foundArg
	for i := 0; i < len(args) && args[i] != endOfOptions; i++ {
		arg := args[i]
		name, value, joined := strings.Cut(arg, "=")
		switch {
		case o.short != "" && name == o.short, len(name) >= len(o.shortest) && strings.HasPrefix(o.long, name):
			// -f=X means X for argparse, not =X
			if joined {
				found = &foundArg{index: i, length: 1, value: value}
				continue
			}
			if i+1 == len(args) || (strings.HasPrefix(args[i+1], "-") && args[i+1] != stdinFile) {
				return nil, false
			}
			found = &foundArg{index: i, length: 2, value: args[i+1]}
			i++
		case o.short != "" && strings.HasPrefix(arg, o.short):
			found = &foundArg{index: i, length: 1, value: strings.TrimPrefix(arg, o.short)}
		}
	}
	return found, true
}

// MasterBindPort returns the value of the --master-bind-port argument, or "" if
// there is none.
func MasterBindPort(args []string) string {
	if found, _ := optionMasterBindPort.findLast(args); found != nil {
		return found.value
	}
	return ""
}

func findLocustfile(args []string) (foundArg, error) {
	found, ok := optionFile.findLast(args)
	switch {
	case !ok:
		return foundArg{}, ErrNoValue
	case found == nil:
		return foundArg{}, ErrNoLocustfile
	case strings.TrimSpace(found.value) == "":
		return foundArg{}, ErrNoValue
	}
	for file := range strings.SplitSeq(found.value, fileSeparator) {
		if strings.TrimSpace(file) == stdinFile {
			return foundArg{}, ErrFetchFromMaster
		}
	}
	return *found, nil
}

// CheckLocustfile returns an error if PrependLocustfile cannot change args.
func CheckLocustfile(args []string) error {
	_, err := findLocustfile(args)
	return err
}

// PrependLocustfile returns args with file in front of the locustfiles that
// Locust loads. The list needs Locust 2.11.0 or later.
func PrependLocustfile(args []string, file string) ([]string, error) {
	found, err := findLocustfile(args)
	if err != nil {
		return nil, err
	}
	return slices.Concat(args[:found.index], []string{flagFile, file + fileSeparator + found.value},
		args[found.index+found.length:]), nil
}
