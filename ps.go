package composefork

import (
	"context"
	"fmt"

	"github.com/docker/compose/v5/pkg/api"
)

// Status is the state of a fork.
type Status struct {
	Project  string // compose project name
	Services []Service
}

// Service is one container of a fork. A scaled service has several.
type Service struct {
	Name   string
	State  string // as reported by docker, such as "running" or "exited"
	Health string // empty if the service has no healthcheck
	Ports  []Port
}

// Port is a container port published on the host.
type Port struct {
	HostIP        string
	HostPort      int
	ContainerPort int
	Protocol      string
}

// Ps reports the fork's services, including any that have exited.
func (c *Client) Ps(ctx context.Context) (*Status, error) {
	project, err := c.loadFork(ctx)
	if err != nil {
		return nil, err
	}

	return c.status(ctx, project.Name)
}

func (c *Client) status(ctx context.Context, name string) (*Status, error) {
	containers, err := c.compose.Ps(ctx, name, api.PsOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("error in ps: %w", err)
	}

	status := &Status{Project: name}
	for _, container := range containers {
		service := Service{
			Name:   container.Service,
			State:  string(container.State),
			Health: string(container.Health),
		}
		for _, publisher := range container.Publishers {
			// Exposed but not published
			if publisher.PublishedPort == 0 {
				continue
			}
			service.Ports = append(service.Ports, Port{
				HostIP:        publisher.URL,
				HostPort:      publisher.PublishedPort,
				ContainerPort: publisher.TargetPort,
				Protocol:      publisher.Protocol,
			})
		}
		status.Services = append(status.Services, service)
	}
	return status, nil
}
