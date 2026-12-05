package cmt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/zfslalala/cmt/internal/browser"
	"github.com/zfslalala/cmt/internal/git"
	"github.com/zfslalala/cmt/internal/llm"
	"github.com/zfslalala/cmt/internal/projectconfig"
	"github.com/zfslalala/cmt/internal/resolve"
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
	if err := resolveConflicts(cmd.Context(), "", opts); err != nil {
		return err
	}
	fmt.Println("全部解决。接下来由你完成：")
	fmt.Println("  git status            # 确认哪些文件已解决")
	fmt.Println("  git diff --cached     # 过一眼合并结果")
	fmt.Println("  git commit            # 沿用 MERGE_MSG")
	fmt.Println("  git push origin <目标分支>")
	return nil
}

// resolveConflicts 是"打开界面逐文件确认"的完整流程，供 qg resolve 与 qg gmt -r 复用。
//
// dir 为空表示当前目录；返回错误表示有文件未接受（或界面/模型不可用），
// 此时已接受的文件保持已写盘、已暂存的状态，不会回滚。
func resolveConflicts(ctx context.Context, dir string, opts resolveOptions) error {
	session, err := resolve.Build(dir)
	if err != nil {
		return err
	}
	fmt.Printf("发现 %d 个冲突文件、%d 处冲突\n", len(session.Files), session.ConflictCount())

	client, aiCfg := newResolveClient(opts)
	if client == nil {
		fmt.Println("未配置模型（qg.hjson 缺失或没有 apiKey）：不调用 AI，请在界面里手动选边。")
	}

	// 一构建完冲突现场就开始跑模型：服务启动、打开浏览器都与这次请求并行，
	// 页面打开时模型往往已经在跑（而不是等页面就绪后才开始）。
	if client != nil && !opts.noAI {
		session.SetAIState("running")
		go func() {
			started := time.Now()
			var results map[string][]string
			var aiErr error
			if os.Getenv("QG_AI_PARALLEL") == "1" {
				results, aiErr = resolve.ResolveAllParallel(context.Background(), client, session.Files, aiCfg, 3)
			} else {
				results, aiErr = resolve.ResolveAll(context.Background(), client, session.Files, aiCfg)
			}
			if aiErr != nil {
				session.SetAIFailed(aiErr.Error())
				fmt.Fprintf(os.Stderr, "⚠ 后台 AI 合并失败：%v\n  可以在界面上手动选边，或点「重新合并未决冲突」重试。\n", aiErr)
				return
			}
			applied := session.ApplyAI(results)
			session.SetAIResult(applied, session.ConflictCount(), time.Since(started).Milliseconds(), aiCfg.Model)
			fmt.Printf("✓ 后台 AI 合并完成：%d 处冲突（1 次请求，%s）\n", applied, time.Since(started).Round(time.Millisecond))
		}()
	}

	srv, err := resolve.NewServer(session, client, aiCfg)
	if err != nil {
		return err
	}
	defer srv.Close()
	srv.Start()
	session.Model = aiCfg.Model

	url := srv.URL()
	fmt.Printf("界面地址：%s\n", url)
	if !opts.noOpen {
		if err := browser.Open(url); err != nil {
			fmt.Fprintf(os.Stderr, "⚠ %v\n", err)
		}
	}
	fmt.Println("在浏览器里逐文件确认；全部处理完会自动结束。Ctrl-C 中途退出时，已接受的文件保持已写盘。")

	waitCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	if err := srv.Wait(waitCtx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}

	for _, line := range session.Summary() {
		fmt.Println(line)
	}
	if un := unresolvedFiles(session); un > 0 {
		return fmt.Errorf("还有 %d 个文件未接受，冲突标记已保留，请手动处理", un)
	}
	return nil
}

// newResolveClient 从 qg.hjson 的 cmt 段构造客户端；未配置密钥时返回 nil。
func newResolveClient(opts resolveOptions) (*llm.Client, resolve.AIConfig) {
	// 原样调用：不限制 max_tokens、不指定 reasoning_effort，优先保证合并质量。
	cfg := resolve.AIConfig{FullFiles: true}
	projectCfg, err := projectconfig.Load()
	if err != nil || projectCfg == nil {
		return nil, cfg
	}
	llmCfg := projectCfg.LLMConfig()
	if strings.TrimSpace(llmCfg.APIKey) == "" {
		return nil, cfg
	}
	if opts.model != "" {
		llmCfg.Model = opts.model
	}
	cfg.Model = llmCfg.Model
	return llm.NewClient(&llmCfg), cfg
}

func unresolvedFiles(session *resolve.Session) int {
	n := 0
	for _, f := range session.Snapshot().Files {
		if f.Status != resolve.StatusAccepted {
			n++
		}
	}
	return n
}
