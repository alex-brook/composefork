package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/alex-brook/composefork"
)

//go:generate go run github.com/alex-brook/composefork/gen

func main() {
	log.SetFlags(0)
	dir := flag.String("dir", "", "worktree to operate on (default: the current directory)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: importer [-dir worktree] up|down|ps|ls|cache|restart [service...]|exec <service> <command> [args...]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	result, err := run(context.Background(), *dir, flag.Arg(0), flag.Args()[1:])
	if exitErr, ok := errors.AsType[*composefork.ExitError](err); ok {
		os.Exit(exitErr.Code)
	}
	if err != nil {
		log.Fatal(err)
	}
	if result != nil {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(result); err != nil {
			log.Fatal(err)
		}
	}
}

func run(ctx context.Context, dir, command string, args []string) (any, error) {
	client, err := composefork.New(composefork.Options{
		Dir:         dir,
		Out:         os.Stderr,
		SystemImage: composeforkImage,
	})
	if err != nil {
		return nil, err
	}

	switch command {
	case "up":
		return client.Up(ctx)
	case "ps":
		return client.Ps(ctx)
	case "ls":
		return client.Ls(ctx)
	case "down":
		return nil, client.Down(ctx)
	case "cache":
		return nil, client.Cache(ctx)
	case "restart":
		return nil, client.Restart(ctx, args...)
	case "exec":
		if len(args) < 2 {
			return nil, errors.New("exec needs a service and a command")
		}
		return nil, client.Exec(ctx, args[0], args[1:]...)
	default:
		return nil, fmt.Errorf("unknown command %q", command)
	}
}
