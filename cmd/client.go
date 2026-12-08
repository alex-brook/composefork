package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/alex-brook/composefork"
	"github.com/spf13/cobra"
)

//go:generate go run github.com/alex-brook/composefork/gen

func newClient(cmd *cobra.Command) (*composefork.Client, error) {
	return composefork.New(composefork.Options{
		Out:         cmd.OutOrStdout(),
		SystemImage: composeforkImage,
	})
}

func printStatus(out io.Writer, status *composefork.Status) {
	fmt.Fprintf(out, "Project: %s\n", status.Project)
	fmt.Fprintf(out, "%-10s %-12s %-12s %s\n", "Service", "State", "Health", "Ports")
	for _, service := range status.Services {
		var ports []string
		for _, port := range service.Ports {
			ports = append(ports, fmt.Sprintf("%s:%d->%d/%s", port.HostIP, port.HostPort, port.ContainerPort, port.Protocol))
		}
		fmt.Fprintf(out, "%-10s %-12s %-12s %s\n", service.Name, service.State, service.Health, strings.Join(ports, ", "))
	}
}
