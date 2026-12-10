package composefork

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/cli/cli-plugins/manager"
	"github.com/docker/cli/cli/config"
	"github.com/spf13/cobra"
)

// TestNewFindsBuildxOutsideDockerConfig proves compose gets buildx from where
// Docker Desktop and Homebrew install it, even when the process can't see the
// user's ~/.docker config. A program run as a service, such as a launchd agent, has
// no cliPluginsExtraDirs or ~/.docker/cli-plugins symlink pointing there. Without
// buildx, compose falls back to the classic builder, which leaves TARGETARCH and the
// other platform args empty.
func TestNewFindsBuildxOutsideDockerConfig(t *testing.T) {
	useDockerConfig(t, t.TempDir())
	installed := t.TempDir()
	buildx := writeBuildx(t, installed)
	useBuildxDirs(t, installed)

	if got := buildxPath(t); got != buildx {
		t.Errorf("buildx = %s, want %s", got, buildx)
	}
}

// TestNewPrefersBuildxInDockerConfig proves a buildx in the user's own
// ~/.docker/cli-plugins still wins over the Docker Desktop and Homebrew dirs that
// composefork adds. The docker CLI searches extra dirs before its config dir, so a
// stale Docker.app left beside OrbStack or Colima would otherwise shadow the buildx
// the user chose, and compose would refuse to build with one older than it needs.
// Dirs the user's own config lists in cliPluginsExtraDirs still come first, as they
// do for the docker CLI.
func TestNewPrefersBuildxInDockerConfig(t *testing.T) {
	dockerConfig := t.TempDir()
	useDockerConfig(t, dockerConfig)
	chosen := writeBuildx(t, filepath.Join(dockerConfig, "cli-plugins"))
	installed := t.TempDir()
	writeBuildx(t, installed)
	useBuildxDirs(t, installed)

	if got := buildxPath(t); got != chosen {
		t.Errorf("buildx = %s, want %s", got, chosen)
	}
}

// config.Dir reads DOCKER_CONFIG only once per process, so set the dir directly
func useDockerConfig(t *testing.T, dir string) {
	original := config.Dir()
	config.SetDir(dir)
	t.Cleanup(func() { config.SetDir(original) })
}

func useBuildxDirs(t *testing.T, dirs ...string) {
	original := buildxDirs
	buildxDirs = dirs
	t.Cleanup(func() { buildxDirs = original })
}

func writeBuildx(t *testing.T, dir string) string {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	buildx := filepath.Join(dir, "docker-buildx")
	metadata := `{"SchemaVersion":"0.1.0","Vendor":"composefork test","Version":"v0.30.0"}`
	if err := os.WriteFile(buildx, []byte("#!/bin/sh\necho '"+metadata+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return buildx
}

func buildxPath(t *testing.T) string {
	client, err := New(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := manager.GetPlugin("buildx", client.docker, &cobra.Command{})
	if err != nil {
		t.Fatalf("buildx not found: %v", err)
	}
	return plugin.Path
}
