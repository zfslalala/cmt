package resolve

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/zfslalala/cmt/internal/git"
)

// 文件处理状态。
const (
	StatusPending  = "pending"
	StatusAccepted = "accepted"
	StatusRejected = "rejected"
)

// 冲突块的来源，前端据此显示「AI 已解决 / 已选 ours …」。
const (
	OriginUnresolved = "unresolved"
	OriginAI         = "ai"
	OriginOurs       = "ours"
	OriginTheirs     = "theirs"
	OriginManual     = "manual"
)

// Resolution 是某个冲突块当前的合并结果。
type Resolution struct {
	Lines  []string `json:"lines"`
	Origin string   `json:"origin"`
}

// FileState 是单个冲突文件在界面上的完整状态。
type FileState struct {
	Path   string `json:"path"`
	Lang   string `json:"lang"`
	Manual bool   `json:"manual,omitempty"`
	Reason string `json:"reason,omitempty"`

	// CRLF 表示原文件使用 Windows 换行，写回时保持同样的风格。
	CRLF bool `json:"crlf,omitempty"`

	Base   []string  `json:"base"`
	Ours   []string  `json:"ours"`
	Theirs []string  `json:"theirs"`
	Segs   []Segment `json:"segs"`
	// Resolutions 的 key 是冲突序号（JSON 里是字符串），只对 conflict 段有意义。
	Resolutions map[string]Resolution `json:"resolutions"`
	Status      string                `json:"status"`
}

// Session 是整次冲突解决的现场：仓库、分支、所有文件。
type Session struct {
	Repo string `json:"repo"`
	// Ours 是当前工作树所在分支（git merge 的 ":2:" 一侧），
	// Theirs 是被合并进来的分支（":3:" 一侧，即 MERGE_HEAD）。
	Ours   string       `json:"oursBranch"`
	Theirs string       `json:"theirsBranch"`
	Dir    string       `json:"-"`
	Files  []*FileState `json:"files"`

	// 0 表示未配置模型；前端据此显示「未配置」并让人手动选边。
	Model    string `json:"model"`
	DirLabel string `json:"dirLabel"`

	// AI 在后台跑的状态：idle / running / done / failed。
	AIState string `json:"aiState"`
	// 命令行阶段跑过一次 AI 的结果，页面据此展示（避免页面再跑一遍）。
	AIApplied   int    `json:"aiApplied"`
	AIConflicts int    `json:"aiConflicts"`
	AIElapsedMs int64  `json:"aiElapsedMs"`
	AIModel     string `json:"aiModel"`
	AIFailed    string `json:"aiFailed,omitempty"`

	mu      sync.Mutex
	decided chan struct{}
	once    sync.Once
}

// File 按路径找文件。
func (s *Session) File(path string) *FileState {
	for _, f := range s.Files {
		if f.Path == path {
			return f
		}
	}
	return nil
}

// Unresolved 返回仍在等待决策的冲突块数量。
func (f *FileState) Unresolved() int {
	n := 0
	for _, r := range f.Resolutions {
		if r.Origin == OriginUnresolved {
			n++
		}
	}
	return n
}

// SetAIResult 记录一次后台 AI 合并的结果，并同时把状态置为 done。
// 后台 goroutine 与界面轮询并发，必须一次性在锁内写完，避免数据竞争。
func (s *Session) SetAIResult(applied, conflicts int, elapsedMs int64, model string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.AIApplied = applied
	s.AIConflicts = conflicts
	s.AIElapsedMs = elapsedMs
	s.AIModel = model
	s.AIState = "done"
}

// SetAIState 更新后台 AI 的状态，供界面轮询展示。
func (s *Session) SetAIState(state string) {
	s.mu.Lock()
	s.AIState = state
	s.mu.Unlock()
}

// SetAIFailed 记录后台 AI 失败原因。
func (s *Session) SetAIFailed(reason string) {
	s.mu.Lock()
	s.AIState = "failed"
	s.AIFailed = reason
	s.mu.Unlock()
}

// ApplyAI 把模型结果填进对应文件；找不到对应冲突时忽略。
// 只覆盖仍是 unresolved 的冲突：界面打开期间用户已经做的决定不会被冲掉。
func (s *Session) ApplyAI(results map[string][]string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	applied := 0
	for id, lines := range results {
		parts := strings.SplitN(id, "#", 2)
		if len(parts) != 2 {
			continue
		}
		idx := atoi(parts[0])
		ci := parts[1]
		if idx < 0 || idx >= len(s.Files) {
			continue
		}
		f := s.Files[idx]
		cur, ok := f.Resolutions[ci]
		if !ok || cur.Origin != OriginUnresolved {
			continue
		}
		f.Resolutions[ci] = Resolution{Lines: lines, Origin: OriginAI}
		applied++
	}
	return applied
}

// Decide 记录一个文件的决策（接受/拒绝），并把它落盘。
//
// 接受：按当前每个冲突块的合并结果拼出完整文件 → 写盘 → git add。
// 拒绝：把文件还原成带冲突标记的状态，交给人工。
func (s *Session) Decide(path, status string, resolutions map[string]Resolution) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	f := s.File(path)
	if f == nil {
		return fmt.Errorf("未知文件: %s", path)
	}
	if status != StatusAccepted && status != StatusRejected {
		return fmt.Errorf("未知决策: %s", status)
	}

	if status == StatusRejected {
		if err := s.restoreMarkers(f); err != nil {
			return err
		}
		f.Status = StatusRejected
		s.maybeSignalDone()
		return nil
	}

	// 合并前端回传的结果（可能被用户手改过）。
	for ci, r := range resolutions {
		if _, ok := f.Resolutions[ci]; !ok {
			continue
		}
		if len(r.Lines) == 0 {
			continue
		}
		f.Resolutions[ci] = Resolution{Lines: r.Lines, Origin: r.Origin}
	}

	if f.Manual {
		// 二进制/单侧删除/超大文件没有三栏，只能整文件采用某一侧。
		r := resolutions["0"]
		switch r.Origin {
		case OriginOurs, OriginTheirs:
			if err := git.CheckoutStage(s.Dir, f.Path, r.Origin == OriginOurs); err != nil {
				return err
			}
			if err := git.StageFile(s.Dir, f.Path); err != nil {
				return err
			}
		default:
			if len(r.Lines) == 0 {
				return fmt.Errorf("%s 无法三栏合并，请选择整文件采用 ours 或 theirs", f.Path)
			}
			if err := s.writeFile(f, r.Lines); err != nil {
				return err
			}
		}
		f.Status = StatusAccepted
		s.maybeSignalDone()
		return nil
	}

	if n := f.Unresolved(); n > 0 {
		return fmt.Errorf("%s 还有 %d 处冲突未解决", f.Path, n)
	}

	lines := mergeFileLines(f)
	if err := s.writeFile(f, lines); err != nil {
		return err
	}
	f.Status = StatusAccepted
	s.maybeSignalDone()
	return nil
}

// mergeFileLines 按分段顺序拼出最终文件内容。
func mergeFileLines(f *FileState) []string {
	var out []string
	for _, seg := range f.Segs {
		switch seg.Kind {
		case SegContext:
			out = append(out, f.Base[seg.S:seg.E]...)
		case SegOurs:
			out = append(out, seg.OursLines...)
		case SegTheirs:
			out = append(out, seg.Theirs...)
		case SegBothEqual:
			out = append(out, seg.OursLines...)
		case SegConflict:
			r := f.Resolutions[itoa(seg.ConflictIndex)]
			out = append(out, r.Lines...)
		}
	}
	return out
}

// Done 返回一个在「所有文件都已决策」时关闭的 channel。
func (s *Session) Done() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.decided == nil {
		s.decided = make(chan struct{})
	}
	return s.decided
}

// AllDecided 判断是否所有文件都已决策。
func (s *Session) AllDecided() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allDecidedLocked()
}

func (s *Session) allDecidedLocked() bool {
	for _, f := range s.Files {
		if f.Status == StatusPending {
			return false
		}
	}
	return len(s.Files) > 0
}

func (s *Session) maybeSignalDone() {
	if s.decided == nil {
		s.decided = make(chan struct{})
	}
	if s.allDecidedLocked() {
		s.once.Do(func() { close(s.decided) })
	}
}

// Snapshot 是发给界面的只读视图（不含锁，可安全复制）。
type Snapshot struct {
	Repo     string       `json:"repo"`
	Ours     string       `json:"oursBranch"`
	Theirs   string       `json:"theirsBranch"`
	Model    string       `json:"model"`
	DirLabel string       `json:"dirLabel"`
	Files    []*FileState `json:"files"`

	AIState     string `json:"aiState"`
	AIApplied   int    `json:"aiApplied"`
	AIConflicts int    `json:"aiConflicts"`
	AIElapsedMs int64  `json:"aiElapsedMs"`
	AIModel     string `json:"aiModel"`
	AIFailed    string `json:"aiFailed,omitempty"`
}

// Snapshot 返回可安全序列化的会话副本（界面读取用）。
func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	clone := Snapshot{
		Repo: s.Repo, Ours: s.Ours, Theirs: s.Theirs,
		Model: s.Model, DirLabel: s.DirLabel,
		AIState:   s.AIState,
		AIApplied: s.AIApplied, AIConflicts: s.AIConflicts,
		AIElapsedMs: s.AIElapsedMs, AIModel: s.AIModel, AIFailed: s.AIFailed,
		Files: make([]*FileState, 0, len(s.Files)),
	}
	for _, f := range s.Files {
		copyF := *f
		copyF.Resolutions = make(map[string]Resolution, len(f.Resolutions))
		for k, v := range f.Resolutions {
			copyF.Resolutions[k] = Resolution{Lines: append([]string(nil), v.Lines...), Origin: v.Origin}
		}
		clone.Files = append(clone.Files, &copyF)
	}
	return clone
}

// conflictCountLocked 是 ConflictCount 的无锁版本，调用方必须已持锁。
func (s *Session) conflictCountLocked() int {
	n := 0
	for _, f := range s.Files {
		n += len(f.Resolutions)
	}
	return n
}

// Summary 返回每个文件的最终状态，供命令结束时的终端输出。
func (s *Session) Summary() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.Files))
	for _, f := range s.Files {
		label := "已接受"
		if f.Status == StatusRejected {
			label = "已拒绝（保留冲突标记）"
		}
		out = append(out, fmt.Sprintf("%s  %s", label, f.Path))
	}
	return out
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// MarshalJSON 保证空切片序列化成 []，前端不用处理 null。
func (f FileState) MarshalJSON() ([]byte, error) {
	type alias FileState
	v := alias(f)
	if v.Base == nil {
		v.Base = []string{}
	}
	if v.Ours == nil {
		v.Ours = []string{}
	}
	if v.Theirs == nil {
		v.Theirs = []string{}
	}
	if v.Segs == nil {
		v.Segs = []Segment{}
	}
	if v.Resolutions == nil {
		v.Resolutions = map[string]Resolution{}
	}
	return json.Marshal(v)
}
