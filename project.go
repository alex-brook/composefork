package composefork

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/cli"
	"github.com/compose-spec/compose-go/v2/consts"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
)

type forkProject struct {
	Parent     *types.Project // the compose project as authored
	Name       string         // fork name: {Parent.Name}-{basename(WorkingDir)}, or a caller-supplied name
	WorkingDir string         // absolute working directory, resolved once
	Env        []string       // replaces the process environment when not nil
}

func newProject(ctx context.Context, dir, customName string, env []string) (*forkProject, error) {
	parent, err := loadComposeProject(ctx, dir, "", env)
	if err != nil {
		return nil, err
	}

	// An empty name means the current worktree's fork; every caller guards the
	// main checkout first. cache supplies its own throwaway name instead.
	name := customName
	if name == "" {
		name = forkName(parent.Name, dir)
	}

	return &forkProject{
		Parent:     parent,
		Name:       name,
		WorkingDir: dir,
		Env:        env,
	}, nil
}

func (p *forkProject) load(ctx context.Context) (*types.Project, error) {
	project, err := loadComposeProject(ctx, p.WorkingDir, p.Name, p.Env)
	if err != nil {
		return nil, err
	}
	applyLabels(project, p.labels())
	// Only forks reach load: up refuses the main checkout, and cache builds a
	// throwaway project, so the parent's authored bindings are never kept here
	applyForkOverrides(project)

	return project, nil
}

func projectLabels(projectName, dir string) map[string]string {
	return map[string]string{
		projectLabel: projectName, // shared group id / discovery marker
		dirLabel:     dir,         // dir path the fork was created from
	}
}

func (p *forkProject) labels() map[string]string {
	return projectLabels(p.Parent.Name, p.WorkingDir)
}

func forkName(parentName, workingDir string) string {
	return fmt.Sprintf("%s-%s", parentName, filepath.Base(workingDir))
}

func applyLabels(project *types.Project, labels map[string]string) {
	for name, srv := range project.Services {
		if srv.CustomLabels == nil {
			srv.CustomLabels = types.Labels{}
		}
		// Default labels
		srv.CustomLabels[api.ProjectLabel] = project.Name
		srv.CustomLabels[api.ServiceLabel] = srv.Name
		srv.CustomLabels[api.OneoffLabel] = "False"
		srv.CustomLabels[api.WorkingDirLabel] = project.WorkingDir
		srv.CustomLabels[api.ConfigFilesLabel] = strings.Join(project.ComposeFiles, ",")

		// Custom labels
		maps.Copy(srv.CustomLabels, labels)

		project.Services[name] = srv
	}
	for name, vol := range project.Volumes {
		if vol.CustomLabels == nil {
			vol.CustomLabels = types.Labels{}
		}
		maps.Copy(vol.CustomLabels, labels)
		project.Volumes[name] = vol
	}

	for name, net := range project.Networks {
		if net.CustomLabels == nil {
			net.CustomLabels = types.Labels{}
		}
		maps.Copy(net.CustomLabels, labels)
		project.Networks[name] = net
	}
}

func applyForkOverrides(project *types.Project) {
	for name, srv := range project.Services {
		for i := range srv.Ports {
			srv.Ports[i].Published = ""
			srv.Ports[i].HostIP = "127.0.0.1"
		}
		project.Services[name] = srv
	}
}

func loadComposeProject(ctx context.Context, dir, name string, env []string) (*types.Project, error) {
	processEnv := cli.WithOsEnv
	if env != nil {
		// WithEnv overwrites, so PWD goes last to stay the worktree
		processEnv = cli.WithEnv(append(slices.Clone(env), "PWD="+dir))
	}
	opts, err := cli.NewProjectOptions(
		nil,
		cli.WithWorkingDirectory(dir),
		cli.WithEnv([]string{"PWD=" + dir}),
		processEnv,
		cli.WithEnvFiles(),
		cli.WithDotEnv,
		withComposeFileIn(dir),
		cli.WithConfigFileEnv,
		cli.WithDefaultConfigPath,
		cli.WithResolvedPaths(true),
	)
	if err != nil {
		return nil, err
	}

	// Compose resolves the project's own paths against its first config file, which
	// an explicit working directory would override
	if len(opts.ConfigPaths) > 0 {
		opts.WorkingDir = ""
	}

	if name != "" {
		opts.Environment["COMPOSE_PROJECT_NAME"] = name
	}

	return opts.LoadProject(ctx)
}

func withComposeFileIn(dir string) cli.ProjectOptionsFn {
	return func(o *cli.ProjectOptions) error {
		files, ok := o.Environment[consts.ComposeFilePath]
		if !ok {
			return nil
		}
		sep := o.Environment[consts.ComposePathSeparator]
		if sep == "" {
			sep = string(os.PathListSeparator)
		}

		// compose-go resolves these against the process's directory, which need not
		// be the worktree's
		paths := strings.Split(files, sep)
		for i, path := range paths {
			if path != "-" && !filepath.IsAbs(path) {
				paths[i] = filepath.Join(dir, path)
			}
		}
		o.Environment[consts.ComposeFilePath] = strings.Join(paths, sep)
		return nil
	}
}
