package resolve

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zfslalala/cmt/internal/git"
)

// maxMergeLines 是三方合并的行数上限。
// diff 已改成 Hirschberg 线性空间（内存 O(n+m)），限制主要来自时间：
// 实测 2000 行约 31ms、5000 行约 196ms、10000 行约 890ms（两侧各算一次）。
// 再大就交给人工，避免打开界面时卡住。
const maxMergeLines = 10000

// Build 读取 dir 中的冲突现场，构造可直接交给界面的会话。
//
// 不是文本冲突（二进制、一侧删除）的文件标记为 Manual，界面上只提供
// 「整文件采用某一侧 / 拒绝」两种操作，不送模型。
func Build(dir string) (*Session, error) {
	conflicts, err := git.ConflictedFiles(dir)
	if err != nil {
		return nil, err
	}
	if len(conflicts) == 0 {
		return nil, fmt.Errorf("当前没有未解决的冲突")
	}

	s := &Session{Dir: dir, Files: make([]*FileState, 0, len(conflicts))}
	s.DirLabel = dir
	if s.DirLabel == "" {
		s.DirLabel = "."
	}
	if repo, err := git.RepoRootIn(dir); err == nil {
		s.Repo = repo
	}
	if ours, err := git.CurrentBranchIn(dir); err == nil {
		s.Ours = ours
	}
	if theirs, err := git.MergeHeadBranch(dir); err == nil {
		s.Theirs = theirs
	}

	for _, cf := range conflicts {
		// 三方内容已由 ConflictedFiles 读取时带出，这里不再重复执行 git。
		f := &FileState{
			Path:        cf.Path,
			Lang:        languageOf(cf.Path),
			Manual:      cf.Manual,
			Reason:      cf.Reason,
			CRLF:        usesCRLF(cf.OursContent, cf.BaseContent, cf.TheirsContent),
			Base:        SplitLines(cf.BaseContent),
			Ours:        SplitLines(cf.OursContent),
			Theirs:      SplitLines(cf.TheirsContent),
			Resolutions: map[string]Resolution{},
			Status:      StatusPending,
		}
		if cf.Binary {
			// 二进制内容对界面没有意义，别塞进 JSON（会变成几 MB 的乱码）。
			f.Base, f.Ours, f.Theirs = nil, nil, nil
		}
		if !f.Manual && maxInt(len(f.Base), len(f.Ours), len(f.Theirs)) > maxMergeLines {
			f.Manual = true
			f.Reason = fmt.Sprintf("文件超过 %d 行，不走三栏合并", maxMergeLines)
		}
		if !f.Manual {
			f.Segs = Merge3(f.Base, f.Ours, f.Theirs)
			for _, seg := range f.Segs {
				if seg.Kind != SegConflict {
					continue
				}
				f.Resolutions[itoa(seg.ConflictIndex)] = Resolution{
					Lines:  nil,
					Origin: OriginUnresolved,
				}
			}
			if len(f.Segs) == 0 {
				// 权限变更、重命名等冲突可能没有可渲染的分段：交给人工整文件选边，
				// 否则界面会只剩表头（看起来像空白），接受时还可能写出空文件。
				f.Manual = true
				f.Reason = "没有可合并的分段（可能是权限或重命名冲突）"
			}
			if len(f.Resolutions) == 0 {
				// 三方自动合并就能解决（没有真冲突块），不需要人决策。
				f.Status = StatusPending
			}
		}
		s.Files = append(s.Files, f)
	}
	return s, nil
}

// ConflictCount 返回会话里需要决策的冲突块总数。
func (s *Session) ConflictCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conflictCountLocked()
}

// TextFileCount 返回会送模型的文件数。
func (s *Session) TextFileCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, f := range s.Files {
		if !f.Manual && len(f.Resolutions) > 0 {
			n++
		}
	}
	return n
}

func maxInt(vals ...int) int {
	m := 0
	for _, v := range vals {
		if v > m {
			m = v
		}
	}
	return m
}

func languageOf(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "Go"
	case ".js", ".mjs", ".cjs":
		return "JavaScript"
	case ".ts", ".tsx":
		return "TypeScript"
	case ".py":
		return "Python"
	case ".java":
		return "Java"
	case ".rs":
		return "Rust"
	case ".md":
		return "Markdown"
	case ".json":
		return "JSON"
	case ".yaml", ".yml":
		return "YAML"
	case ".hjson":
		return "Hjson"
	case ".sum":
		return "lockfile"
	case ".lock":
		return "lockfile"
	default:
		return ""
	}
}

// usesCRLF 判断原文件是否使用 Windows 换行；优先看 ours（目标分支）。
func usesCRLF(contents ...[]byte) bool {
	for _, content := range contents {
		if len(content) > 0 {
			return bytes.Contains(content, []byte("\r\n"))
		}
	}
	return false
}
