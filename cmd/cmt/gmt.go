package cmt

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/zfslalala/cmt/internal/build"
	"github.com/zfslalala/cmt/internal/conflictui"
	"github.com/zfslalala/cmt/internal/git"
	"github.com/zfslalala/cmt/internal/projectconfig"
	"github.com/zfslalala/cmt/internal/prompt"
)

type gmtOptions struct {
	build bool
}

func newGMTCommand() *cobra.Command {
	opts := gmtOptions{}
	cmd := &cobra.Command{
		Use:   "gmt <target-branch>",
		Short: "将当前分支同步到目标分支",
		Long: "将目标分支同步到远程最新，再把当前分支合并进去，推送目标分支后回到当前分支。\n" +
			"当前分支有未提交变更时会提示输入提交内容，先完成提交并推送当前分支再合并。\n" +
			"合并产生冲突时自动打开三栏界面逐块解决；解决后自动提交合并、推送目标分支并切回当前分支。\n" +
			"没有配置模型（qg.hjson 缺失或没有 apiKey）时不调用 AI，界面里手动选边即可。",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			branches, err := git.LocalBranches("")
			if err != nil {
				return nil, cobra.ShellCompDirectiveError
			}
			current, _ := git.CurrentBranch()
			out := make([]string, 0, len(branches))
			for _, b := range branches {
				if b != current {
					out = append(out, b)
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGMT(cmd, args, opts)
		},
	}
	cmd.Flags().BoolVarP(&opts.build, "build", "b", false, "推送成功后触发构建（读取仓库根 qg.hjson）")
	return cmd
}

func runGMT(cmd *cobra.Command, args []string, opts gmtOptions) error {
	if !git.IsGitRepo() {
		return fmt.Errorf("当前目录不是 Git 仓库")
	}

	targetBranch := args[0]
	currentBranch, err := git.CurrentBranch()
	if err != nil {
		return fmt.Errorf("获取当前分支失败: %w", err)
	}

	// 合并前先处理当前分支的未提交变更：提示输入提交内容，提交并推送，
	// 让合并进目标分支的是本地最新代码。取消或失败时不动合并现场。
	if err := commitLocalChangesIfAny(currentBranch, os.Stdin); err != nil {
		return err
	}

	fmt.Printf("正在将当前分支 %s 合并到 %s 并推送...\n", currentBranch, targetBranch)

	// 冲突一律进三栏界面：能调模型就由 AI 先给结果，没配置模型就纯手动。
	syncOpts := git.SyncOptions{
		OnConflict: func(cc git.ConflictContext) error {
			where := cc.Dir
			if where == "" {
				where = "当前工作树"
			}
			fmt.Printf("检测到冲突（%s）：打开界面逐块解决...\n", where)
			return conflictui.Run(cmd.Context(), cc.Dir, conflictui.Options{})
		},
	}

	if err := git.SyncBranchFromCurrentWith(targetBranch, syncOpts); err != nil {
		return err
	}

	fmt.Printf("同步完成，当前分支仍为 %s\n", currentBranch)

	if opts.build {
		triggerBuilds(targetBranch)
	}
	return nil
}

// commitLocalChangesIfAny 检查当前工作区是否有未提交变更。
// 有变更时列出变更文件并提示用户输入提交内容（空行结束），随后依次暂存、
// 提交、推送当前分支；输入为空视为放弃本次合并。工作区干净时直接返回 nil。
func commitLocalChangesIfAny(branch string, in io.Reader) error {
	hasChanges, err := git.HasUncommittedChanges()
	if err != nil {
		return fmt.Errorf("检查工作区变更失败: %w", err)
	}
	if !hasChanges {
		return nil
	}

	fmt.Printf("检测到当前分支 %s 有未提交的本地变更：\n", branch)
	if lines, statusErr := git.WorkingTreeStatusLines(); statusErr != nil {
		fmt.Fprintf(os.Stderr, "⚠ 获取变更列表失败: %v\n", statusErr)
	} else {
		for _, line := range lines {
			fmt.Printf("  %s\n", line)
		}
	}

	fmt.Println("请输入提交内容（空行结束；直接回车放弃本次合并）:")
	message, err := prompt.ReadMultiline(in)
	if err != nil {
		return fmt.Errorf("读取提交内容失败: %w", err)
	}
	if message == "" {
		return fmt.Errorf("未输入提交内容，已取消合并；本地变更未提交，可用 git commit 手动处理")
	}

	fmt.Println("正在暂存所有变更...")
	if err := git.AddAll(); err != nil {
		return fmt.Errorf("暂存失败: %w", err)
	}

	fmt.Println("正在提交本地仓库...")
	if err := git.Commit(message); err != nil {
		return fmt.Errorf("提交失败: %w", err)
	}

	fmt.Printf("正在推送当前分支 %s...\n", branch)
	if err := git.Push(); err != nil {
		return fmt.Errorf("推送当前分支 %s 失败: %w", branch, err)
	}

	fmt.Println("提交并推送完成，开始合并...")
	return nil
}

// triggerBuilds 依次执行 qg.hjson 中目标分支的构建命令。
// 单条失败仅警告并继续执行后续命令,不影响已完成的合并推送结果。
func triggerBuilds(branch string) {
	cfg, err := projectconfig.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠ 读取 qg.hjson 失败: %v\n", err)
		return
	}

	entry, ok := cfg.EntryFor(branch)
	if !ok {
		fmt.Printf("qg.hjson 中未配置 %s 的构建命令，跳过触发\n", branch)
		return
	}

	total := len(entry.Curl)
	fmt.Printf("正在触发 %s 构建（%d 个命令）...\n", branch, total)

	success := 0
	for i, rawCmd := range entry.Curl {
		cmdStr := build.EnsureFailFlag(rawCmd)
		if err := build.RunCommand(cmdStr); err != nil {
			fmt.Fprintf(os.Stderr, "✗ [%d/%d] 执行失败: %v（请按序号检查 qg.hjson 中的对应命令）\n", i+1, total, err)
			continue
		}
		success++
		fmt.Printf("✓ [%d/%d] 完成\n", i+1, total)
	}

	if success < total {
		fmt.Fprintf(os.Stderr, "⚠ 构建触发完成：%d/%d 成功（合并推送已成功，不受影响）\n", success, total)
	} else {
		fmt.Printf("构建触发完成：%d/%d 成功\n", success, total)
	}
}

func printMergeConflictInstructions(conflictErr *git.MergeConflictError) {
	fmt.Fprintf(os.Stderr, "合并冲突：自动合并 %s 到 %s 失败，已回滚合并现场。\n", conflictErr.SourceBranch, conflictErr.TargetBranch)
	if conflictErr.WorktreePath == "" {
		fmt.Fprintln(os.Stderr, "当前已切换到目标分支，请手动执行合并并处理冲突。")
	} else {
		fmt.Fprintf(os.Stderr, "目标分支位于 worktree：%s\n", conflictErr.WorktreePath)
		fmt.Fprintf(os.Stderr, "请进入该目录手动执行合并并处理冲突：cd %s\n", conflictErr.WorktreePath)
	}
	fmt.Fprintln(os.Stderr, "处理步骤：")
	fmt.Fprintln(os.Stderr, "  git status")
	fmt.Fprintf(os.Stderr, "  git merge %s\n", conflictErr.SourceBranch)
	fmt.Fprintln(os.Stderr, "  解决冲突后执行 git add <文件>")
	fmt.Fprintln(os.Stderr, "  git commit")
	fmt.Fprintf(os.Stderr, "  git push origin %s\n", conflictErr.TargetBranch)
}
