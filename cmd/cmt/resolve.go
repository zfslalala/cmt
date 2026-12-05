package cmt

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/zfslalala/cmt/internal/conflictui"
	"github.com/zfslalala/cmt/internal/git"
)

// resolveOptions 是冲突界面流程的可选项。
type resolveOptions struct {
	noAI   bool
	noOpen bool
	model  string
}

func newResolveCommand() *cobra.Command {
	opts := resolveOptions{}
	cmd := &cobra.Command{
		Use:   "resolve",
		Short: "在浏览器里逐块解决合并冲突",
		Long: "读取当前合并冲突的三方内容，用一次模型请求给出每处冲突的合并结果，" +
			"然后在浏览器里逐文件确认：接受就写入并 git add，拒绝就还原冲突标记。\n" +
			"不会 commit、不会 push，也不会编译或跑测试——剩下的交给用户。\n" +
			"适用于手动 git merge / git pull / rebase 之后的冲突现场；" +
			"由 qg 自己发起的同步用 qg gmt <目标分支> -r 即可。",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runResolve(cmd, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.noAI, "no-ai", false, "不调用模型，只打开三栏界面手动解决")
	cmd.Flags().BoolVar(&opts.noOpen, "no-open", false, "不自动打开浏览器，只打印地址")
	cmd.Flags().StringVar(&opts.model, "model", "", "覆盖 qg.hjson 里的 cmt.model")
	return cmd
}

func runResolve(cmd *cobra.Command, opts resolveOptions) error {
	if !git.IsGitRepo() {
		return fmt.Errorf("当前目录不是 Git 仓库")
	}
	if !git.MergeInProgress("") {
		return fmt.Errorf("当前没有进行中的合并\n请先执行 git merge <分支>，出现冲突后再运行 qg resolve")
	}
	if err := conflictui.Run(cmd.Context(), "", conflictui.Options{
		NoAI:   opts.noAI,
		NoOpen: opts.noOpen,
		Model:  opts.model,
	}); err != nil {
		return err
	}
	fmt.Println("全部解决。接下来由你完成：")
	fmt.Println("  git status            # 确认哪些文件已解决")
	fmt.Println("  git diff --cached     # 过一眼合并结果")
	fmt.Println("  git commit            # 沿用 MERGE_MSG")
	fmt.Println("  git push origin <目标分支>")
	return nil
}
