package main

import (
	"fmt"

	"github.com/luscis/goroce/internal/tokenfile"
)

func tokenCommand(args []string) error {
	name := "token"
	if len(args) > 0 && (args[0] == "path" || args[0] == "reset" || args[0] == "recover" || args[0] == "rotate") {
		name += " " + args[0]
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "help" {
		if name == "token" && len(args) > 1 {
			return showHelp(append([]string{"token"}, args[1:]...))
		}
		args = []string{"--help"}
	}
	if name == "token" && len(args) == 0 {
		args = []string{"--help"}
	}
	fs := commandFlags(name, args)
	port := fs.Int("port", 8080, "Local controller port")
	file := fs.String("token-file", "", "Use the same token file as serve")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if name == "token" || fs.NArg() != 0 {
		return fmt.Errorf("Usage  goroce token <path|recover|rotate|reset> [options]. Run goroce help token for details")
	}
	path, err := tokenfile.Path(*file, *port)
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
