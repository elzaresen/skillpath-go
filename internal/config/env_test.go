package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/elzaresen/skillpath-go/internal/config"
)

func write(t *testing.T, dir, name, body string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadEnvPrecedence(t *testing.T) {
	dir := t.TempDir()
	first := write(t, dir, "first.env", "SP_TEST_KEY=from-first\nSP_TEST_SHELL=from-file\n", 0o600)
	second := write(t, dir, "second.env", "export SP_TEST_KEY=from-second\nSP_TEST_ONLY_SECOND=\"quoted value\"\n", 0o644)

	t.Setenv("SP_TEST_SHELL", "from-shell")
	// Make sure the other variables start unset, and are cleaned up afterwards.
	for _, k := range []string{"SP_TEST_KEY", "SP_TEST_ONLY_SECOND"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}

	l, err := config.LoadEnv([]string{first, filepath.Join(dir, "missing.env"), second}, false)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct{ key, want, source string }{
		{"SP_TEST_KEY", "from-first", first},              // earlier file wins
		{"SP_TEST_SHELL", "from-shell", config.FromShell}, // shell wins over files
		{"SP_TEST_ONLY_SECOND", "quoted value", second},
	}
	for _, tt := range tests {
		if got := os.Getenv(tt.key); got != tt.want {
			t.Errorf("%s = %q, want %q", tt.key, got, tt.want)
		}
		if got := l.SourceOf(tt.key); got != tt.source {
			t.Errorf("source of %s = %q, want %q", tt.key, got, tt.source)
		}
	}
	if len(l.Files) != 2 || l.Files[0].TooOpen || !l.Files[1].TooOpen {
		t.Errorf("files = %+v, want 2 with only the second too open", l.Files)
	}
}

func TestLoadEnvRequiredMissing(t *testing.T) {
	if _, err := config.LoadEnv([]string{filepath.Join(t.TempDir(), "nope.env")}, true); err == nil {
		t.Fatal("want error for a missing required env file")
	}
}

func TestMask(t *testing.T) {
	if got := config.Mask("sk-ant-api03-abcdefgh1234"); got != "…1234" {
		t.Errorf("Mask = %q", got)
	}
	if got := config.Mask("short"); got != "****" {
		t.Errorf("Mask(short) = %q", got)
	}
}
