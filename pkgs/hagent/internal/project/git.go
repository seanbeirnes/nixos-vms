package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrNotRepo marks a path that isn't inside a git repository.
var ErrNotRepo = errors.New("not a git repository")

// fallbackBase is the branch new worktrees start from when origin has no HEAD.
const fallbackBase = "origin/main"

// git runs git in dir and returns its trimmed stdout; failures carry git's stderr.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// MainCheckout returns the real path of the main checkout of the repo holding path, even when path is
// a linked worktree, so every agent's worktree comes from Sean's checkout.
func MainCheckout(ctx context.Context, path string) (string, error) {
	if _, err := git(ctx, path, "rev-parse", "--git-dir"); err != nil {
		return "", fmt.Errorf("%s: %w", path, ErrNotRepo)
	}
	list, err := git(ctx, path, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(list, "\n")
	main, ok := strings.CutPrefix(first, "worktree ")
	if !ok {
		return "", fmt.Errorf("unexpected output from git worktree list in %s", path)
	}
	real, err := filepath.EvalSymlinks(main)
	if err != nil {
		return "", fmt.Errorf("resolving checkout %s: %w", main, err)
	}
	return real, nil
}

// BaseRef fetches origin and returns the remote default branch new worktrees start from:
// origin/HEAD, falling back to origin/main.
func BaseRef(ctx context.Context, repo string) (string, error) {
	if _, err := git(ctx, repo, "fetch", "--quiet", "origin"); err != nil {
		return "", fmt.Errorf("could not fetch origin in %s: %w", repo, err)
	}
	ref, err := git(ctx, repo, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil || ref == "" {
		ref = fallbackBase
	}
	if _, err := git(ctx, repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
		return "", fmt.Errorf("%s has no %s to branch from", repo, ref)
	}
	return ref, nil
}

// BranchExists reports whether a local branch exists in repo.
func BranchExists(ctx context.Context, repo, branch string) bool {
	_, err := git(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// AddWorktree creates a worktree at an absolute path on a new, untracked branch from base, so git never
// resolves the path through a symlink.
func AddWorktree(ctx context.Context, repo, path, branch, base string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("worktree path %s must be absolute", path)
	}
	_, err := git(ctx, repo, "worktree", "add", "--quiet", "--no-track", "-b", branch, path, base)
	return err
}
