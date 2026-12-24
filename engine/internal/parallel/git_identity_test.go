package parallel

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEngineCommitIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	const engine = "devrites-engine <engine@devrites.invalid>"
	for _, tc := range []struct {
		name   string
		config map[string]string
		env    map[string]string
		want   string
	}{
		{"no identity", nil, nil, engine + "|" + engine},
		{
			"git config",
			map[string]string{"user.name": "Repo Owner", "user.email": "owner@example.invalid"},
			nil,
			"Repo Owner <owner@example.invalid>|Repo Owner <owner@example.invalid>",
		},
		{
			"environment for one role",
			map[string]string{"user.name": "Repo Owner", "user.email": "owner@example.invalid"},
			map[string]string{"GIT_AUTHOR_NAME": "Env Author", "GIT_AUTHOR_EMAIL": "env@example.invalid"},
			"Env Author <env@example.invalid>|Repo Owner <owner@example.invalid>",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
				t.Setenv(key, tc.env[key])
				if tc.env[key] == "" {
					if err := os.Unsetenv(key); err != nil {
						t.Fatal(err)
					}
				}
			}
			repo, _ := setupRepo(t)
			for key, value := range tc.config {
				gitOk(t, repo, "config", key, value)
			}
			if err := os.WriteFile(filepath.Join(repo, "src", "a.go"), []byte("package changed\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := stagePathsAndCommit(repo, "change", []string{"src/a.go"}); err != nil {
				t.Fatal(err)
			}
			if got := gitOk(t, repo, "log", "-1", "--format=%an <%ae>|%cn <%ce>"); got != tc.want {
				t.Fatalf("commit identity = %q, want %q", got, tc.want)
			}
		})
	}
}
