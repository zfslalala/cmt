package git

import (
	"fmt"
	"strings"
)

const defaultRemote = "origin"

// MergeConflictError 表示合并产生冲突，失败的自动合并已被回滚。
type MergeConflictError struct {
	SourceBranch string
	TargetBranch string
	WorktreePath string
	Cause        error
}

func (e *MergeConflictError) Error() string {
	if e.WorktreePath != "" {
		return fmt.Sprintf("合并到 %s 时发生冲突，已回滚自动合并，请在 worktree %s 手动合并", e.TargetBranch, e.WorktreePath)
	}
	return fmt.Sprintf("合并到 %s 时发生冲突，已回滚自动合并，请在目标分支手动合并", e.TargetBranch)
}

func (e *MergeConflictError) Unwrap() error {
	return e.Cause
}

// WorktreePathForBranch 获取指定分支所在的 worktree 路径
func WorktreePathForBranch(branch string) (string, bool, error) {
	worktrees, err := Worktrees()
	if err != nil {
		return "", false, err
	}

	for _, worktree := range worktrees {
		if worktree.Branch == branch {
			return worktree.Path, true, nil
		}
	}

	return "", false, nil
}

// ConflictContext 描述一次冲突现场，交给调用方决定如何解决。
type ConflictContext struct {
	// Dir 是发生冲突的工作树（空表示当前目录）。
	Dir          string
	SourceBranch string
	TargetBranch string
}

// SyncOptions 控制合并冲突时的行为。
//
// OnConflict 为 nil 时保持历史行为：冲突立刻回滚并返回 *MergeConflictError。
// 非 nil 时保留冲突现场并调用它；返回 nil 表示已解决，随后提交合并并继续推送；
// 返回错误表示放弃，此时会回滚合并并返回错误。
type SyncOptions struct {
	OnConflict func(ConflictContext) error
}

// SyncBranchFromCurrent 将当前分支合并到目标分支，推送后回到当前分支。
// 合并冲突时自动回滚失败的 merge，并提示用户手动合并。
func SyncBranchFromCurrent(targetBranch string) error {
	return SyncBranchFromCurrentWith(targetBranch, SyncOptions{})
}

// SyncBranchFromCurrentWith 与 SyncBranchFromCurrent 相同，可自定义冲突处理。
func SyncBranchFromCurrentWith(targetBranch string, opts SyncOptions) (err error) {
	targetBranch = strings.TrimSpace(targetBranch)
	if targetBranch == "" {
		return fmt.Errorf("目标分支不能为空")
	}

	if !branchExists(targetBranch) {
		return fmt.Errorf("目标分支 %s 不存在，请确认分支名", targetBranch)
	}

	currentBranch, err := CurrentBranch()
	if err != nil {
		return err
	}
	if currentBranch == targetBranch {
		return fmt.Errorf("当前已经在 %s 分支，无需同步", targetBranch)
	}

	if err := requireCleanWorktree(""); err != nil {
		return err
	}

	targetPath, targetIsWorktree, err := WorktreePathForBranch(targetBranch)
	if err != nil {
		return err
	}
	if targetIsWorktree {
		return syncInWorktreeWith(targetPath, currentBranch, targetBranch, opts)
	}

	if err := checkoutBranch(targetBranch); err != nil {
		return err
	}

	restoreSource := true
	defer func() {
		if !restoreSource {
			return
		}
		if checkoutErr := checkoutBranch(currentBranch); checkoutErr != nil {
			if err != nil {
				err = fmt.Errorf("%w; 另外切回 %s 分支失败: %v", err, currentBranch, checkoutErr)
				return
			}
			err = fmt.Errorf("同步已执行，但切回 %s 分支失败: %w", currentBranch, checkoutErr)
		}
	}()

	// 合并前先将目标分支同步到远程最新
	if err := pullLatest(""); err != nil {
		if hasMergeConflicts("") {
			_ = abortPull("")
			restoreSource = false
			return &MergeConflictError{SourceBranch: defaultRemote + "/" + targetBranch, TargetBranch: targetBranch, Cause: err}
		}
		return fmt.Errorf("拉取 %s 分支最新代码失败: %w", targetBranch, err)
	}

	if err := mergeBranch(currentBranch); err != nil {
		if hasMergeConflicts("") {
			if err := resolveConflictSite(opts, "", currentBranch, targetBranch); err != nil {
				_ = abortMerge()
				restoreSource = false
				return err
			}
			if err := commitMerge(""); err != nil {
				_ = abortMerge()
				restoreSource = false
				return fmt.Errorf("冲突已解决，但提交合并失败: %w", err)
			}
		} else {
			return fmt.Errorf("合并 %s 到 %s 失败: %w", currentBranch, targetBranch, err)
		}
	}

	if err := pushBranch(defaultRemote, targetBranch); err != nil {
		return fmt.Errorf("合并已完成，但推送 %s 失败: %w\n目标分支 %s 上已有未推送的合并提交，请处理后再手动执行 git push origin %s", targetBranch, err, targetBranch, targetBranch)
	}
	return nil
}

func syncInWorktreeWith(worktreePath, sourceBranch, targetBranch string, opts SyncOptions) error {
	if err := requireCleanWorktree(worktreePath); err != nil {
		return fmt.Errorf("目标分支 %s 所在 worktree 不干净: %w，路径: %s", targetBranch, err, worktreePath)
	}

	// 合并前先将 worktree 中的目标分支同步到远程最新
	if err := pullLatest(worktreePath); err != nil {
		if hasMergeConflicts(worktreePath) {
			_ = abortPull(worktreePath)
			return &MergeConflictError{
				SourceBranch: defaultRemote + "/" + targetBranch,
				TargetBranch: targetBranch,
				WorktreePath: worktreePath,
				Cause:        err,
			}
		}
		return fmt.Errorf("拉取目标分支 %s 最新代码失败: %w", targetBranch, err)
	}

	if err := mergeBranchInDir(worktreePath, sourceBranch); err != nil {
		if hasMergeConflicts(worktreePath) {
			if err := resolveConflictSite(opts, worktreePath, sourceBranch, targetBranch); err != nil {
				_ = abortMergeInDir(worktreePath)
				return err
			}
			if err := commitMerge(worktreePath); err != nil {
				_ = abortMergeInDir(worktreePath)
				return fmt.Errorf("冲突已解决，但提交合并失败: %w", err)
			}
		} else {
			return fmt.Errorf("在 worktree %s 合并 %s 到 %s 失败: %w", worktreePath, sourceBranch, targetBranch, err)
		}
	}

	if err := pushBranchInDir(worktreePath, defaultRemote, targetBranch); err != nil {
		return fmt.Errorf("合并已完成，但推送 %s 失败: %w\nworktree %s 的 %s 分支上已有未推送的合并提交，请处理后再手动执行 git push origin %s", targetBranch, err, worktreePath, targetBranch, targetBranch)
	}
	return nil
}

// resolveConflictSite 把冲突现场交给调用方的 OnConflict；未配置钩子时保持历史行为。
func resolveConflictSite(opts SyncOptions, dir, sourceBranch, targetBranch string) error {
	if opts.OnConflict == nil {
		if dir == "" {
			return &MergeConflictError{SourceBranch: sourceBranch, TargetBranch: targetBranch}
		}
		return &MergeConflictError{SourceBranch: sourceBranch, TargetBranch: targetBranch, WorktreePath: dir}
	}
	if err := opts.OnConflict(ConflictContext{Dir: dir, SourceBranch: sourceBranch, TargetBranch: targetBranch}); err != nil {
		return &MergeConflictError{
			SourceBranch: sourceBranch,
			TargetBranch: targetBranch,
			WorktreePath: dir,
			Cause:        err,
		}
	}
	return nil
}

// commitMerge 提交冲突已全部解决的合并（沿用 git 生成的 MERGE_MSG）。
func commitMerge(dir string) error {
	_, err := runGitInDir(dir, "commit", "--no-edit")
	return err
}

func requireCleanWorktree(dir string) error {
	hasChanges, err := hasUncommittedChangesInDir(dir)
	if err != nil {
		return err
	}
	if hasChanges {
		if dir == "" {
			return fmt.Errorf("当前工作区有未提交变更，请先提交或暂存后再执行")
		}
		return fmt.Errorf("工作区有未提交变更")
	}
	return nil
}

func hasMergeConflicts(dir string) bool {
	output, err := runGitInDir(dir, "diff", "--name-only", "--diff-filter=U")
	return err == nil && strings.TrimSpace(output) != ""
}

// branchExists 检查本地分支是否存在
func branchExists(branch string) bool {
	_, err := runGit("rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

func checkoutBranch(branch string) error {
	_, err := runGit("checkout", branch)
	return err
}

func mergeBranch(branch string) error {
	return mergeBranchInDir("", branch)
}

func abortMerge() error {
	return abortMergeInDir("")
}

func mergeBranchInDir(dir, branch string) error {
	_, err := runGitInDir(dir, "merge", branch)
	return err
}

func abortMergeInDir(dir string) error {
	_, err := runGitInDir(dir, "merge", "--abort")
	return err
}

func pushBranch(remote, branch string) error {
	return pushBranchInDir("", remote, branch)
}

func pushBranchInDir(dir, remote, branch string) error {
	_, err := runGitInDir(dir, "push", remote, branch)
	return err
}

// pullLatest 将 dir 中当前分支与远程同步（git pull）。
// 分支未配置 upstream（如本地新分支）时跳过，返回 nil。
func pullLatest(dir string) error {
	branch, err := CurrentBranchIn(dir)
	if err != nil {
		return err
	}
	hasUpstream, err := branchHasUpstreamInDir(dir, branch)
	if err != nil {
		return err
	}
	if !hasUpstream {
		return nil
	}

	_, err = runGitInDir(dir, "pull")
	return err
}

// abortPull 回滚 pull 失败留下的冲突状态（兼容 merge 与 rebase 两种冲突模式）。
func abortPull(dir string) error {
	if _, err := runGitInDir(dir, "merge", "--abort"); err == nil {
		return nil
	}
	_, err := runGitInDir(dir, "rebase", "--abort")
	return err
}

// LocalBranches 返回本地分支名（按名字排序），用于 shell 补全。
func LocalBranches(dir string) ([]string, error) {
	out, err := runGitInDir(dir, "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return nil, err
	}
	return splitNonEmpty(out), nil
}

// RemoteBranches 返回指定远程下的分支名（去掉 "origin/" 前缀）。
func RemoteBranches(dir, remote string) ([]string, error) {
	out, err := runGitInDir(dir, "for-each-ref", "--format=%(refname:short)", "refs/remotes/"+remote)
	if err != nil {
		return nil, err
	}
	var names []string
	prefix := remote + "/"
	for _, name := range splitNonEmpty(out) {
		if strings.HasPrefix(name, prefix) {
			name = strings.TrimPrefix(name, prefix)
		}
		if name == "HEAD" || name == "" {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

func splitNonEmpty(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return names
}
