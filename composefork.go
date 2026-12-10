// Package composefork runs an isolated copy of a docker compose project for each
// git worktree.
package composefork

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/config"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
)

// ErrMainWorktree is returned by every operation on a fork when Options.Dir is in
// the main checkout, which has no fork.
var ErrMainWorktree = errors.New(`composefork must run in a worktree, not the main checkout.
Create a worktree and enter it first, for example:
  git worktree add ../my-feature
  cd ../my-feature`)

// ErrNoSystemImage is returned by [Client.Cache] when Options.SystemImage is empty.
var ErrNoSystemImage = errors.New("no system image: generate one with github.com/alex-brook/composefork/gen and set Options.SystemImage")

// Options configures a [Client]. The zero value is usable.
type Options struct {
	// Dir is the root of the worktree to operate on. Defaults to the current
	// directory.
	Dir string

	// Out receives progress, build output and the output of Exec. Defaults to
	// io.Discard.
	Out io.Writer

	// SystemImage is the image that saves and restores cached volumes. Importers
	// embed it by adding this to a file in their own package:
	//
	//	//go:generate go run github.com/alex-brook/composefork/gen
	//
	// and passing the generated composeforkImage. Without it Cache fails, and Up
	// starts forks with empty volumes.
	SystemImage []byte
}

// Client operates on the fork belonging to one worktree.
type Client struct {
	dir         string
	out         io.Writer
	systemImage []byte
	docker      *command.DockerCli
	compose     api.Compose
	log         *log.Logger
}

// New returns a Client configured by opts.
func New(opts Options) (*Client, error) {
	// Abs resolves an empty path to the current directory
	dir, err := filepath.Abs(opts.Dir)
	if err != nil {
		return nil, err
	}
	out := opts.Out
	if out == nil {
		out = io.Discard
	}

	docker, err := command.NewDockerCli()
	if err != nil {
		return nil, fmt.Errorf("error creating docker cli: %w", err)
	}
	if err := docker.Initialize(&flags.ClientOptions{}, command.WithOutputStream(out), command.WithErrorStream(out)); err != nil {
		return nil, fmt.Errorf("error initializing docker cli: %w", err)
	}
	// Without buildx compose falls back to the classic builder (TARGETARCH empty), and a
	// service may not reach the user's ~/.docker. Extra dirs are searched first, so the
	// config's own plugin dir goes ahead of ours to keep a buildx there winning
	cfg := docker.ConfigFile()
	cfg.CLIPluginsExtraDirs = append(cfg.CLIPluginsExtraDirs, filepath.Join(config.Dir(), "cli-plugins"))
	cfg.CLIPluginsExtraDirs = append(cfg.CLIPluginsExtraDirs, buildxDirs...)

	// Setting compose streams is what makes exec honor out — the lib only wraps
	// the CLI's streams when they're provided here
	service, err := compose.NewComposeService(docker, compose.WithStreams(out, out, os.Stdin))
	if err != nil {
		return nil, fmt.Errorf("error creating compose service: %w", err)
	}

	return &Client{
		dir:         dir,
		out:         out,
		systemImage: opts.SystemImage,
		docker:      docker,
		compose:     service,
		log:         log.New(out, "", log.LstdFlags),
	}, nil
}

func (c *Client) loadFork(ctx context.Context) (*forkProject, error) {
	if err := requireWorktree(c.dir); err != nil {
		return nil, err
	}

	project, err := newProject(ctx, c.dir, "")
	if err != nil {
		return nil, fmt.Errorf("error loading project: %w", err)
	}
	return project, nil
}
