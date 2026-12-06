// Package conflictui 承载"打开冲突界面、等待用户决策"的完整流程，
// 与 cobra 命令层解耦，便于单独测试与复用（qg resolve / qg gmt）。
package conflictui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/zfslalala/cmt/internal/browser"
	"github.com/zfslalala/cmt/internal/llm"
	"github.com/zfslalala/cmt/internal/projectconfig"
	"github.com/zfslalala/cmt/internal/resolve"
)

// Options 控制冲突界面的行为。
type Options struct {
	// NoAI 为 true 时不调用模型，只打开界面手动解决。
	NoAI bool
	// NoOpen 为 true 时不自动打开浏览器，只打印地址。
	NoOpen bool
	// Model 覆盖 qg.hjson 里的 cmt.model。
	Model string
}

// Run 执行"打开界面逐文件确认"的完整流程。
//
// dir 为空表示当前目录；返回错误表示有文件未接受（或界面/模型不可用），
// 此时已接受的文件保持已写盘、已暂存的状态，不会回滚。
func Run(ctx context.Context, dir string, opts Options) error {
	session, err := resolve.Build(dir)
	if err != nil {
		return err
	}
	fmt.Printf("发现 %d 个冲突文件、%d 处冲突\n", len(session.Files), session.ConflictCount())

	client, aiCfg := Client(opts)
	if client == nil {
		fmt.Println("未配置模型（qg.hjson 缺失或没有 apiKey）：不调用 AI，请在界面里手动选边。")
	}

	// 一构建完冲突现场就开始跑模型：服务启动、打开浏览器都与这次请求并行，
	// 页面打开时模型往往已经在跑（而不是等页面就绪后才开始）。
	if client != nil && !opts.NoAI {
		session.SetAIState("running")
		go func() {
			started := time.Now()
			applied := 0
			var aiErr error
			mode := "整批"

			var results map[string][]string
			if os.Getenv("QG_AI_PARALLEL") == "1" {
				mode = "并发"
				results, aiErr = resolve.ResolveAllParallel(context.Background(), client, session.Files, aiCfg, 3)
			} else {
				results, aiErr = resolve.ResolveAll(context.Background(), client, session.Files, aiCfg)
			}
			if aiErr == nil {
				applied = session.ApplyAI(results)
			}

			if aiErr != nil && applied == 0 {
				session.SetAIFailed(aiErr.Error())
				fmt.Fprintf(os.Stderr, "⚠ 后台 AI 合并失败：%v\n  可以在界面上手动选边，或点「重新合并未决冲突」重试。\n", aiErr)
				return
			}
			session.SetAIResult(applied, session.ConflictCount(), time.Since(started).Milliseconds(), aiCfg.Model)
			if aiErr == nil {
				fmt.Printf("✓ 后台 AI 合并完成：%d 处冲突（%s，%s）\n", applied, mode, time.Since(started).Round(time.Millisecond))
			}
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
	if !opts.NoOpen {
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
	if un := UnresolvedFiles(session); un > 0 {
		return fmt.Errorf("还有 %d 个文件未接受，冲突标记已保留，请手动处理", un)
	}
	return nil
}

// newResolveClient 从 qg.hjson 的 cmt 段构造客户端；未配置密钥时返回 nil。
// Client 从 qg.hjson 的 cmt 段构造模型客户端；未配置密钥时返回 nil。
func Client(opts Options) (*llm.Client, resolve.AIConfig) {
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
	if opts.Model != "" {
		llmCfg.Model = opts.Model
	}
	cfg.Model = llmCfg.Model
	cfg.MaxTokens = llmCfg.MaxTokens
	// 推理强度：qg.hjson 的 cmt.reasoningEffort，环境变量优先（方便临时提速）
	cfg.ReasoningEffort = strings.TrimSpace(projectCfg.Cmt.ReasoningEffort)
	if v := strings.TrimSpace(os.Getenv("QG_AI_REASONING")); v != "" {
		cfg.ReasoningEffort = v
	}
	return llm.NewClient(&llmCfg), cfg
}

// UnresolvedFiles 统计还没被接受的文件数。
func UnresolvedFiles(session *resolve.Session) int {
	n := 0
	for _, f := range session.Snapshot().Files {
		if f.Status != resolve.StatusAccepted {
			n++
		}
	}
	return n
}
