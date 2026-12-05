package resolve

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zfslalala/cmt/internal/git"
)

// maxMergeLines 是三方合并的行数上限：diff 用的是 O(n*m) 内存的 LCS，
// 几千行就会吃掉几十 MB，超过这个规模直接交给人工。
const maxMergeLines = 2000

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
		base, ours, theirs, err := git.ConflictThreeWay(dir, cf.Path)
		if err != nil {
			return nil, err
		}
		f := &FileState{
			Path:        cf.Path,
			Lang:        languageOf(cf.Path),
			Manual:      cf.Manual,
			Reason:      cf.Reason,
			Base:        SplitLines(base),
			Ours:        SplitLines(ours),
			Theirs:      SplitLines(theirs),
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
	n := 0
	for _, f := range s.Files {
		n += len(f.Resolutions)
	}
	return n
}

// TextFileCount 返回会送模型的文件数。
func (s *Session) TextFileCount() int {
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
