// Vibekill checks Go, TypeScript, JavaScript, Java and Python code for comments
// that are missing, too long or only repeat the code, and for other problems.
//
// Usage:
//
//	vibekill <command> [flags] [arguments]
//
// Without a command, it lists the commands. The exit code is 1 if a check set
// to error finds something or explain finds that an import is not allowed, and
// 2 on errors.
package main

import (
	"fmt"
	"os"
	"slices"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage(os.Stderr)
		os.Exit(2)
	}
	if slices.Contains([]string{"help", "-h", "-help", "--help"}, args[0]) {
		usage(os.Stdout)
		return
	}
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })
	if i < 0 {
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		usage(os.Stderr)
		os.Exit(2)
	}
	useWorkDirOnDisk()
	ok, err := commands[i].run(commands[i].flags(), args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if !ok {
		os.Exit(1)
	}
}
