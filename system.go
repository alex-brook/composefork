package composefork

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/alex-brook/composefork/internal"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func (c *Client) createSystemContainer(ctx context.Context, labels map[string]string, opts client.ContainerCreateOptions) (string, error) {
	docker := c.docker.Client()

	// Load the bundled alpine image
	resp, err := docker.ImageLoad(ctx, bytes.NewReader(c.systemImage))
	if err != nil {
		return "", fmt.Errorf("error loading image: %w", err)
	}
	defer resp.Close()
	_, err = io.Copy(io.Discard, resp)
	if err != nil {
		return "", fmt.Errorf("error loading image: %w", err)
	}

	if opts.Config == nil {
		opts.Config = &container.Config{}
	}
	if opts.HostConfig == nil {
		opts.HostConfig = &container.HostConfig{}
	}

	opts.Config.Image = internal.SYSTEM_IMAGE
	opts.Config.Labels = labels
	createResp, err := docker.ContainerCreate(ctx, opts)
	if err != nil {
		return "", fmt.Errorf("error creating container: %w", err)
	}
	_, err = docker.ContainerStart(ctx, createResp.ID, client.ContainerStartOptions{})
	if err != nil {
		return "", fmt.Errorf("error creating container: %w", err)
	}

	return createResp.ID, nil
}
