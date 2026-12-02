package ccr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigDirUsesEnvVarWhenSet(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/custom/config")
	if got := configDir(); got != "/custom/config" {
		t.Errorf("configDir() = %q, want /custom/config", got)
	}
}

func TestConfigDirFallsBackToHomeClaudeDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home dir available: %v", err)
	}
	want := filepath.Join(home, ".claude")
	if got := configDir(); got != want {
		t.Errorf("configDir() = %q, want %q", got, want)
	}
}

func TestEncodeProjectDir(t *testing.T) {
	for in, want := range map[string]string{
		"/Users/me/my_proj.v2": "-Users-me-my-proj-v2",
		"C:\\work":             "C--work",
		// one dash per character, not per byte
		"/tmp/日本語": "-tmp----",
		"":         "",
	} {
		if got := encodeProjectDir(in); got != want {
			t.Errorf("encodeProjectDir(%q) = %q, want %q", in, got, want)
		}
	}
}
