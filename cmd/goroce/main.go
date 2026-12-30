package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/luscis/goroce/internal/buildinfo"
	"github.com/luscis/goroce/internal/controller"
	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/node"
)

func runCLI(args []string) error {
	if len(args) == 0 {
		return showHelp(nil)
	}
	name, args := args[0], args[1:]
	if helpArg(name) {
		return showHelp(args)
	}
	if name == "--version" {
		name = "version"
	}
	if len(args) == 1 && args[0] == "help" {
		args = []string{"--help"}
	}
	fs := commandFlags(name, args)
	switch name {
	case "version", "collect", "restore-lossless":
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("Usage  goroce %s", name)
		}
		if name == "restore-lossless" {
			return driver.RestoreLossless()
		}
		if name == "collect" {
			ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
			defer cancel()
			return driver.Collect(ctx, os.Stdout)
		}
		fmt.Println("GoRoCE", buildinfo.Version)
		return nil
	case "api":
		return apiCommand(fs, args)
	case "token":
		return tokenCommand(args)
	case "invite":
		return controller.Invite(fs, args)
	case "join":
		return node.Join(fs, args)
	case "enroll":
		return controller.Enroll(fs, args)
	case "inspect":
		return inspect(fs, args)
	case "probe":
		return probePorts(fs, args)
	case "check":
		return check(fs, args)
	case "serve":
		return controller.Serve(fs, args)
	default:
		return fmt.Errorf("unknown command %q. Run goroce help", name)
	}
}

func main() {
	if err := runCLI(os.Args[1:]); err != nil && err != flag.ErrHelp {
		log.Fatal(err)
	}
}
