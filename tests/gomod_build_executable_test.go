package tests

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Requirements 1–2, 67–68 (repository root is parent of this module).

func TestReq01_GoModDeclaresModuleAdaptivelbAndGo122(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, "module adaptivelb") {
		t.Fatal("go.mod must declare module adaptivelb")
	}
	if !strings.Contains(s, "go 1.22") {
		t.Fatal("go.mod must set go 1.22")
	}
}

func TestReq02_GoBuildAllPackagesInModuleSucceeds(t *testing.T) {
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = filepath.Join("..")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go build ./... failed: %v\n%s", err, stderr.String())
	}
}

func TestReq02b_ParentGoModHasNoVersionedThirdPartyRequires(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Contains(s, "github.com/") || strings.Contains(s, "golang.org/x/") {
		t.Fatalf("go.mod must not add third-party module paths (stdlib-only service)")
	}
}

func TestReq67_BinaryAcceptsConfigFlagAndRuns(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "adaptivelb")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/adaptivelb")
	cmd.Dir = filepath.Join("..")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build cmd: %v\n%s", err, out)
	}
	run := exec.Command(bin, "-config=/this/path/does/not/exist.json")
	var errBuf bytes.Buffer
	run.Stderr = &errBuf
	run.Stdout = nil
	err = run.Run()
	if err == nil {
		t.Fatal("expected non-zero exit for missing config file")
	}
	if strings.TrimSpace(errBuf.String()) == "" {
		t.Fatal("expected non-empty stderr on failed startup")
	}
}

func TestReq68_ProcessExitsCodeOneOnInvalidConfigPath(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "adaptivelb")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/adaptivelb")
	cmd.Dir = filepath.Join("..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	run := exec.Command(bin, "-config="+filepath.Join(t.TempDir(), "missing.json"))
	var stderr bytes.Buffer
	run.Stderr = &stderr
	err := run.Run()
	if err == nil {
		t.Fatal("expected exit error")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected exit status error, got %v", err)
	}
	if exitErr.ExitCode() != 1 {
		t.Fatalf("expected exit code 1, got %d", exitErr.ExitCode())
	}
	if strings.TrimSpace(stderr.String()) == "" {
		t.Fatal("expected non-empty stderr")
	}
}
