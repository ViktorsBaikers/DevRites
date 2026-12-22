package lib

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/devrites/devrites/internal/devritespaths"
	"github.com/devrites/devrites/internal/gitenv"
)

const (
	gitCommandTimeout = 30 * time.Second
	gitOutputLimit    = 16 << 20
)

type cappedGitOutput struct {
	mu        sync.Mutex
	buffer    bytes.Buffer
	truncated bool
}

func (w *cappedGitOutput) Len() int { return w.buffer.Len() }

func (w *cappedGitOutput) Bytes() []byte { return w.buffer.Bytes() }

func (w *cappedGitOutput) String() string { return w.buffer.String() }

func (w *cappedGitOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	remaining := gitOutputLimit - w.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = w.buffer.Write(p[:remaining])
			w.truncated = true
		} else {
			_, _ = w.buffer.Write(p)
		}
	} else {
		w.truncated = true
	}
	return len(p), nil
}

type gitCommandError struct {
	args     []string
	output   string
	exitCode int
	err      error
}

func (e *gitCommandError) Error() string {
	detail := strings.TrimSpace(e.output)
	if detail == "" {
		return fmt.Sprintf("git %s: %v", strings.Join(e.args, " "), e.err)
	}
	return fmt.Sprintf("git %s: %v: %s", strings.Join(e.args, " "), e.err, detail)
}

func (e *gitCommandError) Unwrap() error { return e.err }

func runGitCommand(dir string, env []string, args ...string) ([]byte, error) {
	return runGitCommandIO(dir, env, nil, nil, args...)
}

func runGitCommandIO(dir string, env []string, input []byte, stdout io.Writer, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitCommandTimeout)
	defer cancel()
	commandArgs := append([]string{"-C", dir}, args...)
	// #nosec G204 -- git -C <operator repo dir>; fixed binary, sanitized env
	cmd := exec.CommandContext(ctx, "git", commandArgs...)
	cmd.WaitDelay = 2 * time.Second
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	if env == nil {
		env = os.Environ()
	}
	env = gitenv.Sanitize(env)
	cmd.Env = append(
		env,
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"GIT_PAGER=cat",
		"PAGER=cat",
		"LC_ALL=C",
	)
	// stderr gets its own buffer: git warnings (e.g. core.autocrlf) must never
	// be parsed as output, only reported when the command fails.
	var output, errOutput cappedGitOutput
	if stdout == nil {
		cmd.Stdout = &output
	} else {
		cmd.Stdout = stdout
	}
	cmd.Stderr = &errOutput
	err := cmd.Run()
	if err == nil {
		if output.truncated {
			return nil, &gitCommandError{args: args, exitCode: 0, err: errors.New("git output exceeds limit")}
		}
		return output.Bytes(), nil
	}
	code := -1
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exitErr.ExitCode()
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	detail := errOutput.String()
	if errOutput.truncated {
		detail += "\n[git output truncated]"
	}
	return nil, &gitCommandError{
		args:     args,
		output:   detail,
		exitCode: code,
		err:      err,
	}
}

// gitDiffNames lists the paths that differ, relative to gitRoot. With one ref it
// diffs the working tree against that ref; with two it diffs the two tree objects.
// Renames are split into their deletion and addition so both names surface, and
// -z keeps non-ASCII paths unquoted.
func gitDiffNames(gitRoot string, refs ...string) ([]string, error) {
	args := append([]string{"diff", "--name-only", "--no-renames", "-z"}, refs...)
	out, err := runGitCommand(gitRoot, nil, args...)
	if err != nil {
		return nil, err
	}
	var paths []string
	for path := range strings.SplitSeq(string(out), "\x00") {
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// argAt returns args[i] or "": the Go analogue of bash's ${N:-} positional reads.
func argAt(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

func featureDir(root, slug string) string {
	return devritespaths.FeatureDir(root, slug)
}

func activeSlug(root string) string {
	slug, err := devritespaths.ActiveSlug(root)
	if err != nil {
		return ""
	}
	return slug
}

// splitLinesNoTrailing splits data into lines, treating CRLF as LF.
func splitLinesNoTrailing(data []byte) []string {
	value := strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if value == "" {
		return nil
	}
	return strings.Split(value, "\n")
}
