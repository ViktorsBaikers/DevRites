package parallel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/devrites/devrites/internal/gitenv"
)

var gitTimeout = 60 * time.Second

// gitWaitDelay bounds how long git() waits for output pipes to close after the
// timeout kill; a hook grandchild may keep them open.
const gitWaitDelay = 5 * time.Second

func git(repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	// #nosec G204 -- git -C <worktree>; fixed binary, sanitized env
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	env := append(gitenv.Sanitize(os.Environ()),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"GIT_PAGER=cat",
		"PAGER=cat",
		"LC_ALL=C",
	)
	if gitOpNeedsIdentity(args) {
		env = ensureGitIdentityEnv(ctx, repo, env)
	}
	cmd.Env = env
	cmd.WaitDelay = gitWaitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := strings.TrimSpace(stdout.String())
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = out
		}
		if ctx.Err() != nil {
			return out, fmt.Errorf("git %s: %w", strings.Join(args, " "), ctx.Err())
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return out, fmt.Errorf("git %s: exit %d: %s", strings.Join(args, " "), exitErr.ExitCode(), detail)
		}
		return out, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, detail)
	}
	return out, nil
}

func gitOpNeedsIdentity(args []string) bool {
	for _, a := range args {
		switch a {
		case "cherry-pick", "commit", "merge", "rebase", "am":
			return true
		}
	}
	return false
}

// ensureGitIdentityEnv fills author/committer when the host has none (common on
// CI images). GIT_* identity variables override git config, so each role is
// filled only when git finds no explicit identity for it.
func ensureGitIdentityEnv(ctx context.Context, repo string, env []string) []string {
	have := make(map[string]bool, len(env))
	for _, e := range env {
		if i := strings.IndexByte(e, '='); i > 0 {
			have[e[:i]] = true
		}
	}
	for _, role := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		// #nosec G204 -- fixed binary and role names, sanitized env
		cmd := exec.CommandContext(ctx, "git", "-C", repo, "-c", "user.useConfigOnly=true", "var", role+"_IDENT")
		cmd.Env = env
		if cmd.Run() == nil {
			continue
		}
		if !have[role+"_NAME"] {
			env = append(env, role+"_NAME=devrites-engine")
		}
		if !have[role+"_EMAIL"] {
			env = append(env, role+"_EMAIL=engine@devrites.invalid")
		}
	}
	return env
}

func revParse(repo, rev string) (string, error) {
	return git(repo, "rev-parse", "--verify", rev+"^{commit}")
}

func isAncestor(repo, ancestor, descendant string) (bool, error) {
	_, err := git(repo, "merge-base", "--is-ancestor", ancestor, descendant)
	if err == nil {
		return true, nil
	}
	if strings.Contains(err.Error(), "exit 1") {
		return false, nil
	}
	return false, err
}

func diffNames(repo, a, b string) ([]string, error) {
	// --no-renames reports a rename's source as a deletion; -z keeps paths raw
	// instead of C-quoted.
	out, err := git(repo, "diff", "--name-only", "--no-renames", "-z", a, b)
	if err != nil {
		return nil, err
	}
	out = strings.TrimSuffix(out, "\x00")
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\x00"), nil
}

func headSHA(repo string) (string, error) {
	return revParse(repo, "HEAD")
}

// ensureScratchExcluded lists the parallel worktree root in .git/info/exclude
// so control `git status`/`git add -A` never sees nested worker worktrees.
// Best-effort: an unwritable exclude file must not fail create.
func ensureScratchExcluded(repo string) {
	gitDir, err := git(repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repo, gitDir)
	}
	excludePath := filepath.Join(gitDir, "info", "exclude")
	const line = ".scratch/parallel-wt/"
	// #nosec G304 -- exclude file inside the repo's own resolved git dir
	if data, err := os.ReadFile(excludePath); err == nil && strings.Contains(string(data), line) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return
	}
	// #nosec G304 -- exclude file inside the repo's own resolved git dir
	f, err := os.OpenFile(excludePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = fmt.Fprintln(f, line)
}

func porcelainDirtyPaths(repo string, paths []string) (bool, error) {
	args := append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, paths...)
	out, err := git(repo, args...)
	if err != nil {
		return false, err
	}
	return out != "", nil
}

// stagePathsAndCommit commits every change under paths (modifications,
// deletions, and untracked files) and returns the new HEAD sha.
func stagePathsAndCommit(repo, msg string, paths []string) (string, error) {
	addArgs := append([]string{"add", "-A", "--ignore-errors", "--"}, paths...)
	if _, err := git(repo, addArgs...); err != nil {
		return "", err
	}
	if _, err := git(repo, "commit", "-m", msg); err != nil {
		return "", err
	}
	return headSHA(repo)
}

func branchExists(repo, branch string) (bool, error) {
	_, err := git(repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}
	if strings.Contains(err.Error(), "exit 1") {
		return false, nil
	}
	return false, err
}

func deleteBranch(repo, branch string) error {
	exists, err := branchExists(repo, branch)
	if err != nil || !exists {
		return err
	}
	tip, err := revParse(repo, "refs/heads/"+branch)
	if err != nil {
		return err
	}
	return deleteBranchAt(repo, branch, tip)
}

// Bind deletion to the observed tip without bypassing checked-out branch safety.
func deleteBranchAt(repo, branch, tip string) error {
	worktrees, err := git(repo, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return err
	}
	for _, field := range strings.Split(worktrees, "\x00") {
		if field == "branch refs/heads/"+branch {
			return fmt.Errorf("branch %s remains checked out in a registered worktree", branch)
		}
	}
	_, err = git(repo, "update-ref", "-d", "refs/heads/"+branch, tip)
	return err
}

func worktreeAdd(repo, path, branch, startPoint string) error {
	_, err := git(repo, "worktree", "add", "-b", branch, resolvedPath(path), startPoint)
	return err
}

// AddDetachedWorktree checks rev out at path on no branch, for a throwaway
// copy that must leave no ref behind; RemoveWorktree undoes it.
func AddDetachedWorktree(repo, path, rev string) error {
	_, err := git(repo, "worktree", "add", "--detach", path, rev)
	return err
}

// RemoveWorktree force-removes a caller-owned throwaway worktree. A Git
// refusal never grants permission to recursively delete its remaining data.
func RemoveWorktree(repo, path string) error {
	_, err := git(repo, "worktree", "remove", "--force", resolvedPath(path))
	return err
}

func worktreeRemove(repo, path string) error {
	_, err := git(repo, "worktree", "remove", resolvedPath(path))
	return err
}

// registeredWorktrees returns the symlink-resolved paths git lists as
// worktrees of repo: the only authoritative record of what worktree add made.
func registeredWorktrees(repo string) (map[string]bool, error) {
	out, err := git(repo, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, line := range strings.Split(out, "\x00") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			set[resolvedPath(p)] = true
		}
	}
	return set, nil
}

// RegisteredWorktrees is registeredWorktrees for callers outside the package.
func RegisteredWorktrees(repo string) (map[string]bool, error) { return registeredWorktrees(repo) }

func resolvedPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	original := filepath.Clean(p)
	prefix, suffix := original, ""
	for {
		if resolved, err := filepath.EvalSymlinks(prefix); err == nil {
			return filepath.Join(resolved, suffix)
		} else if !os.IsNotExist(err) {
			return original
		}
		parent := filepath.Dir(prefix)
		if parent == prefix {
			return original
		}
		// Missing leaves must retain their existing ancestors' canonical identity.
		suffix = filepath.Join(filepath.Base(prefix), suffix)
		prefix = parent
	}
}

// createdWorktree reports whether p is a registered worktree. A path that is
// not on disk has nothing to delete, so it is not refused.
func createdWorktree(registered map[string]bool, p string) bool {
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return os.IsNotExist(err)
	}
	return registered[r]
}

func mergeFFOnly(repo, commit string) error {
	_, err := git(repo, "merge", "--ff-only", commit)
	return err
}

func commitSubject(repo, rev string) (string, error) {
	return git(repo, "log", "-1", "--format=%s", rev)
}

func cherryPickNoCommit(repo, fromExclusive, toInclusive string) error {
	_, err := git(repo, "cherry-pick", "-n", fromExclusive+".."+toInclusive)
	return err
}

func cherryPickAbort(repo string) {
	_, _ = git(repo, "cherry-pick", "--abort")
}

func cherryPickQuit(repo string) {
	_, _ = git(repo, "cherry-pick", "--quit")
}
