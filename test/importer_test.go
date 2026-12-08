package test

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"github.com/alex-brook/composefork"
)

// TestImporter proves a separate module can generate the system image, build
// against the API and run. That is easy to break without noticing, since every
// other test sees files a consumer's copy of the module wouldn't have.
func TestImporter(t *testing.T) {
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("go", args...)
		cmd.Dir = "importer"
		// Our dependency bumps leave the importer's go.mod behind, which a real
		// consumer would fix with go mod tidy
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go %v: %v", args, err)
		}
		return out
	}

	run("generate")
	var forks []composefork.Fork
	if out := run("run", ".", "ls"); json.Unmarshal(out, &forks) != nil {
		t.Errorf("ls printed %q, want JSON", out)
	}
}
