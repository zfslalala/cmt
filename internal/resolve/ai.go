// Package resolve 把合并冲突的三方内容整理成界面数据，调用模型给出合并结果，
// 并提供一个本地浏览器界面供人逐块确认。
package resolve

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/zfslalala/cmt/internal/llm"
)

const systemPrompt = `你是 git 合并冲突解决器。
输入是 JSON：{"files":[{"path":"...","language":"...",
  "fileBase":[...],"fileOurs":[...],"fileTheirs":[...],
  "conflicts":[{"id":"...","base":[...],"ours":[...],"theirs":[...]}]}]}
fileBase/fileOurs/fileTheirs 是该文件的三份完整内容（公共祖先 / 目标分支 / 源分支），
用来提供 import、类型、函数签名、同文件其它改动等上下文；你只需要对 conflicts 里列出的块给出结果。
ours 是目标分支（当前工作树）的版本，theirs 是要合并进来的分支版本，base 是两者公共祖先。
要求：
1. 为每个冲突给出合并后的完整行数组，必须同时保留两边的意图；与冲突无关的行不要改动。
2. 输出中绝对不能出现 <<<<<<<、=======、>>>>>>> 这类冲突标记。
3. 判断不出业务语义时输出 {"lines":[],"unresolved":true} 表示弃权，不要编造。
4. 只输出 JSON，不要解释，不要代码块围栏：
{"resolutions":[{"id":"<原样回填>","lines":["..."],"unresolved":false}]}`

// AIConfig 是调用模型时的参数。
//
// 默认"原样调用"：不限制 MaxTokens、不指定 ReasoningEffort，
// 让服务端用自己的默认值，优先保证合并质量。
type AIConfig struct {
	Model string
	// ReasoningEffort 为空表示不下发该字段（交给服务端默认）。
	ReasoningEffort string
	// MaxTokens 为 0 表示不下发，交给服务端默认。
	MaxTokens int
	// FullFiles 为 true 时把整份 base/ours/theirs 一起发给模型（默认 true）。
	FullFiles bool
	// Timeout 是整批请求的超时；零值用 15 分钟。
	Timeout time.Duration
}

type aiFile struct {
	Path       string       `json:"path"`
	Language   string       `json:"language"`
	FileBase   []string     `json:"fileBase,omitempty"`
	FileOurs   []string     `json:"fileOurs,omitempty"`
	FileTheirs []string     `json:"fileTheirs,omitempty"`
	Conflicts  []aiConflict `json:"conflicts"`
}

type aiConflict struct {
	ID     string   `json:"id"`
	Base   []string `json:"base"`
	Ours   []string `json:"ours"`
	Theirs []string `json:"theirs"`
}

type aiResponse struct {
	Resolutions []struct {
		ID         string   `json:"id"`
		Lines      []string `json:"lines"`
		Unresolved bool     `json:"unresolved"`
	} `json:"resolutions"`
}

// ResolveAllParallel 每个文件发一个请求、并发执行（默认并发 3），
// 用于大冲突集：单次请求的耗时随冲突数线性增长，拆开并发通常墙钟更短。
// 代价是每个请求都要带一遍系统提示，token 更多。
func ResolveAllParallel(ctx context.Context, client *llm.Client, files []*FileState, cfg AIConfig, concurrency int) (map[string][]string, error) {
	if client == nil {
		return nil, fmt.Errorf("未配置大模型客户端")
	}
	if concurrency <= 0 {
		concurrency = 3
	}

	type job struct {
		index int
		file  *FileState
	}
	var jobs []job
	for i, f := range files {
		if f.Manual {
			continue
		}
		if len(Conflicts(f.Base, f.Segs)) == 0 {
			continue
		}
		jobs = append(jobs, job{index: i, file: f})
	}
	if len(jobs) == 0 {
		return map[string][]string{}, nil
	}

	out := make(map[string][]string)
	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for _, j := range jobs {
		j := j
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			results, err := ResolveAll(ctx, client, []*FileState{j.file}, cfg)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			for k, v := range results {
				out[k] = v
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// ResolveAll 把所有文件的所有冲突打包成「一次请求」发给模型。
//
// 返回 path -> 冲突序号 -> 合并后的行。模型弃权或输出不合法的冲突不会出现在结果里，
// 由调用方保留为未解决状态。
func ResolveAll(ctx context.Context, client *llm.Client, files []*FileState, cfg AIConfig) (map[string][]string, error) {
	if client == nil {
		return nil, fmt.Errorf("未配置大模型客户端")
	}
	payload := buildPayload(files, cfg.FullFiles)
	if len(payload) == 0 {
		return map[string][]string{}, nil
	}

	body, err := json.Marshal(map[string]any{"files": payload})
	if err != nil {
		return nil, fmt.Errorf("构造模型请求失败: %w", err)
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Minute
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	zero := 0.0
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 8000
	}
	// 上游偶发 TLS 断连，重试两次（指数退避）；鉴权/参数错误不重试。
	var text string
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		text, lastErr = client.ChatWithOptions(reqCtx, systemPrompt, string(body), llm.Options{
			Temperature:     &zero,
			MaxTokens:       maxTokens,
			ReasoningEffort: cfg.ReasoningEffort,
		})
		if lastErr == nil {
			break
		}
		if !llm.Retryable(lastErr) || attempt == 2 {
			break
		}
		time.Sleep(time.Duration(attempt+1) * time.Second)
	}
	if lastErr != nil {
		return nil, fmt.Errorf("调用模型失败: %w", lastErr)
	}

	results, parseErr := parseResolutions(text)
	if parseErr == nil {
		return results, nil
	}

	// 输出可能被截断（推理吃掉配额）：用一次显式的大预算重试。
	// 平时不设 max_tokens，只有这里才给上限，避免把截断当成模型不会做。
	retryOpts := llm.Options{Temperature: &zero, MaxTokens: 32000, ReasoningEffort: cfg.ReasoningEffort}
	text2, err2 := client.ChatWithOptions(reqCtx, systemPrompt, string(body), retryOpts)
	if err2 != nil {
		return nil, fmt.Errorf("解析模型输出失败且重试也失败: %w（首次错误: %v）", err2, parseErr)
	}
	return parseResolutions(text2)
}

// maxFullFileLines 是"整份三方内容"送模型的行数上限（三份合计）。
// 超过就只送冲突块，避免超长文件把单次请求推到几十万 token。
const maxFullFileLines = 6000

func buildPayload(files []*FileState, fullFiles bool) []aiFile {
	var out []aiFile
	for fi, f := range files {
		if f.Manual {
			continue
		}
		var conflicts []aiConflict
		for _, c := range Conflicts(f.Base, f.Segs) {
			conflicts = append(conflicts, aiConflict{
				ID:     fmt.Sprintf("%d#%d", fi, c.ConflictIndex),
				Base:   c.Base,
				Ours:   c.OursLines,
				Theirs: c.Theirs,
			})
		}
		if len(conflicts) == 0 {
			continue
		}
		entry := aiFile{Path: f.Path, Language: f.Lang, Conflicts: conflicts}
		if fullFiles && len(f.Base)+len(f.Ours)+len(f.Theirs) <= maxFullFileLines {
			// 整份三方内容：模型能看到 import、类型、函数签名和同文件其它改动。
			// 超长文件只带冲突块，否则一次请求可能是几十万 token。
			entry.FileBase = f.Base
			entry.FileOurs = f.Ours
			entry.FileTheirs = f.Theirs
		}
		out = append(out, entry)
	}
	return out
}

// parseResolutions 从模型输出里取出 JSON 并校验每条结果。
func parseResolutions(text string) (map[string][]string, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")

	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("模型输出里找不到 JSON: %s", excerpt(text))
	}

	var resp aiResponse
	if err := json.Unmarshal([]byte(text[start:end+1]), &resp); err != nil {
		return nil, fmt.Errorf("解析模型输出失败: %w（原文片段: %s）", err, excerpt(text))
	}

	out := make(map[string][]string, len(resp.Resolutions))
	for _, r := range resp.Resolutions {
		if r.Unresolved || len(r.Lines) == 0 || r.ID == "" {
			continue
		}
		if hasConflictMarkers(r.Lines) {
			continue
		}
		out[r.ID] = trimTrailingBlank(r.Lines)
	}
	return out, nil
}

func hasConflictMarkers(lines []string) bool {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<<<<<<<") || strings.HasPrefix(trimmed, "=======") ||
			strings.HasPrefix(trimmed, ">>>>>>>") || strings.HasPrefix(trimmed, "|||||||") {
			return true
		}
	}
	return false
}

func trimTrailingBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func excerpt(text string) string {
	text = strings.ReplaceAll(text, "\n", " ")
	if len(text) > 200 {
		return text[:200] + "…"
	}
	return text
}
