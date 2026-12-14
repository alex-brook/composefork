package composefork

import (
	"context"
	"path/filepath"
	"testing"
)

// TestNewProjectLoadsFromDir proves a project is loaded from the directory asked
// for, not the process's. A program importing composefork drives worktrees it is
// not standing in, so .env, a relative COMPOSE_FILE and ${PWD} all have to come
// from the worktree. Relative paths inside the project still resolve against the
// compose file, as they do for docker compose.
func TestNewProjectLoadsFromDir(t *testing.T) {
	cases := []struct {
		name, composeFile, dotEnv, wantBuild string
	}{
		{"COMPOSE_FILE in .env", ".devcontainer/compose.yml", "COMPOSE_PROJECT_NAME=app\nCOMPOSE_FILE=.devcontainer/compose.yml\n", ".devcontainer/image"},
		{"default compose file", "compose.yml", "COMPOSE_PROJECT_NAME=app\n", "image"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "feature")
			writeUnder(t, dir, ".env", c.dotEnv)
			writeUnder(t, dir, c.composeFile, "services:\n  web:\n    build: ./image\n    environment:\n      HOST: ${PWD}\n")

			// A decoy where the process is standing
			elsewhere := t.TempDir()
			writeUnder(t, elsewhere, ".env", "COMPOSE_PROJECT_NAME=wrong\n")
			writeUnder(t, elsewhere, c.composeFile, "services:\n  wrong:\n    image: wrong\n")
			t.Chdir(elsewhere)

			project, err := newProject(context.Background(), dir, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if project.Name != "app-feature" {
				t.Errorf("Name = %q, want app-feature", project.Name)
			}

			loaded, err := project.load(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			web := loaded.Services["web"]
			if web.Build == nil || web.Build.Context != filepath.Join(dir, c.wantBuild) {
				t.Errorf("build = %+v, want context %s", web.Build, filepath.Join(dir, c.wantBuild))
			}
			if got := web.Environment["HOST"]; got == nil || *got != dir {
				t.Errorf("${PWD} = %v, want %s", got, dir)
			}
		})
	}
}

// TestEnvReplacesTheProcessEnvironment proves an importer can keep its own
// secrets out of the compose file. A program that runs composefork on a branch
// it does not trust holds keys in its environment; with Options.Env set, the
// branch's compose file interpolates only what the importer passed, plus the
// worktree's .env and ${PWD}. Left nil, the process environment applies, as it
// does for the composefork command.
func TestEnvReplacesTheProcessEnvironment(t *testing.T) {
	t.Setenv("IMPORTER_SECRET", "leaked")
	cases := []struct {
		name       string
		env        []string
		wantSecret string
		wantGiven  string
	}{
		{"nil env inherits the process", nil, "leaked", ""},
		{"explicit env replaces it", []string{"GIVEN=yes"}, "", "yes"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "feature")
			writeUnder(t, dir, ".env", "COMPOSE_PROJECT_NAME=app\nFROM_DOTENV=dotenv\n")
			writeUnder(t, dir, "compose.yml", "services:\n  web:\n    image: web\n    environment:\n      SECRET: ${IMPORTER_SECRET:-}\n      GIVEN: ${GIVEN:-}\n      DOTENV: ${FROM_DOTENV}\n      HOST: ${PWD}\n")

			project, err := newProject(context.Background(), dir, "", c.env)
			if err != nil {
				t.Fatal(err)
			}
			loaded, err := project.load(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			env := loaded.Services["web"].Environment
			for key, want := range map[string]string{"SECRET": c.wantSecret, "GIVEN": c.wantGiven, "DOTENV": "dotenv", "HOST": dir} {
				if got := env[key]; got == nil || *got != want {
					t.Errorf("%s = %v, want %q", key, got, want)
				}
			}
		})
	}
}
