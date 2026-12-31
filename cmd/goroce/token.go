package main

import (
	"fmt"

	"github.com/luscis/goroce/internal/cli"
	"github.com/luscis/goroce/internal/tokenfile"
)

func tokenCommand(args []string) error {
	if len(args) > 1 && args[0] == "help" {
		return showHelp(append([]string{"token"}, args[1:]...))
	}
	name := "token"
	if len(args) > 0 && !helpArg(args[0]) {
		name = canonicalCommand("token " + args[0])
		if name != "token path" && name != "token rotate" {
			return fmt.Errorf("Usage  goroce %s", topics["token"].usage)
		}
		args = args[1:]
	}
	if (name == "token" && len(args) == 0) || (len(args) > 0 && args[0] == "help") {
		args = []string{"--help"}
	}
	fs := commandFlags(name, args)
	local := cli.LocalFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if name == "token" || fs.NArg() != 0 {
		return fmt.Errorf("Usage  goroce %s", topics[name].usage)
	}
	path, err := tokenfile.Path(local.TokenFile, local.Port)
	if err != nil {
		return err
	}
	if name == "token path" {
		fmt.Println(path)
		return nil
	}
	if err := tokenfile.Reset(path); err != nil {
		return err
	}
	fmt.Printf("New administrator token written to %s. The controller reads it on the next request.\n", path)
	return nil
}
