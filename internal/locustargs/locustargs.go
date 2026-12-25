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
	flagFile      = "-f"
	flagFileLong  = "--locustfile"
	endOfOptions  = "--"
	stdinFile     = "-"
	fileSeparator = ","
	// Locust accepts an option by any unique start of its name. --logfile and
	// --loglevel start with "--lo" too.
	shortestFileFlag = "--loc"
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

// locustfileArg is the place of a locustfile argument on the command line.
type locustfileArg struct {
	index, length int
	value         string
}

// findLocustfile returns the last locustfile argument, which is the one Locust
// uses. It follows the rules of Python's argparse.
func findLocustfile(args []string) (locustfileArg, error) {
	var found *locustfileArg
	for i := 0; i < len(args) && args[i] != endOfOptions; i++ {
		arg := args[i]
		name, value, joined := strings.Cut(arg, "=")
		switch {
		case name == flagFile, len(name) >= len(shortestFileFlag) && strings.HasPrefix(flagFileLong, name):
			// -f=X means X for argparse, not =X
			if joined {
				found = &locustfileArg{index: i, length: 1, value: value}
				continue
			}
			if i+1 == len(args) || (strings.HasPrefix(args[i+1], "-") && args[i+1] != stdinFile) {
				return locustfileArg{}, ErrNoValue
			}
			found = &locustfileArg{index: i, length: 2, value: args[i+1]}
			i++
		case strings.HasPrefix(arg, flagFile):
			found = &locustfileArg{index: i, length: 1, value: strings.TrimPrefix(arg, flagFile)}
		}
	}

	switch {
	case found == nil:
		return locustfileArg{}, ErrNoLocustfile
	case strings.TrimSpace(found.value) == "":
		return locustfileArg{}, ErrNoValue
	}
	for file := range strings.SplitSeq(found.value, fileSeparator) {
		if strings.TrimSpace(file) == stdinFile {
			return locustfileArg{}, ErrFetchFromMaster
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
