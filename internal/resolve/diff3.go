package resolve

import (
	"encoding/json"
	"strings"
)

// SegmentKind 是一个三方合并分段里，某一段相对 base 的变化类型。
type SegmentKind string

const (
	// SegContext 双方都没改动的上下文。
	SegContext SegmentKind = "ctx"
	// SegOurs 只有 ours 改动了这一段（自动并入结果）。
	SegOurs SegmentKind = "ours"
	// SegTheirs 只有 theirs 改动了这一段（自动并入结果）。
	SegTheirs SegmentKind = "theirs"
	// SegBothEqual 双方都改了，但改成了同样的内容。
	SegBothEqual SegmentKind = "both-equal"
	// SegConflict 双方都改了且结果不同，需要人（或模型）决策。
	SegConflict SegmentKind = "conflict"
)

// Segment 是三方合并结果中的一段，行号以 base 为坐标。
type Segment struct {
	Kind      SegmentKind `json:"kind"`
	S         int         `json:"s"`
	E         int         `json:"e"`
	OursLines []string    `json:"oursLines,omitempty"`
	Theirs    []string    `json:"theirsLines,omitempty"`
	// ConflictIndex 只在 Kind == SegConflict 时有意义，从 0 递增。
	ConflictIndex int `json:"-"`
}

// segmentJSON 是 Segment 的线上形态：conflictIndex 只冲突段出现，
// 且 0 也必须出现（用指针而不是 omitempty）。
type segmentJSON struct {
	Kind          SegmentKind `json:"kind"`
	S             int         `json:"s"`
	E             int         `json:"e"`
	OursLines     []string    `json:"oursLines,omitempty"`
	TheirsLines   []string    `json:"theirsLines,omitempty"`
	ConflictIndex *int        `json:"conflictIndex,omitempty"`
}

// MarshalJSON 让冲突段一定带上 conflictIndex（包括 0）。
func (s Segment) MarshalJSON() ([]byte, error) {
	v := segmentJSON{Kind: s.Kind, S: s.S, E: s.E, OursLines: s.OursLines, TheirsLines: s.Theirs}
	if s.Kind == SegConflict {
		idx := s.ConflictIndex
		v.ConflictIndex = &idx
	}
	return json.Marshal(v)
}

// Conflict 是"需要决策"的那一类分段的视图，供构造模型请求使用。
type Conflict struct {
	Segment
	Base []string
}

// op 是行级 diff 的一步。
type op struct {
	t  byte // '=' 相等, 'd' 删除（a 有 b 无）, 'i' 插入（b 有 a 无）
	ai int
	bi int
}

// change 是 other 相对 base 的一处改动（base 坐标）。
type change struct {
	start int
	end   int
	lines []string
}

// taggedChange 是带来源侧的改动。
type taggedChange struct {
	change
	side string
}

// Merge3 对 base/ours/theirs 做三方合并分段。
//
// 判定规则与 git 的 diff3 一致：
//   - 只有一侧改动 → 该侧改动自动生效（SegOurs / SegTheirs）；
//   - 两侧改动落在同一段且结果相同 → SegBothEqual；
//   - 两侧改动落在同一段且结果不同 → SegConflict。
func Merge3(base, ours, theirs []string) []Segment {
	oc := sideChanges(base, ours)
	tc := sideChanges(base, theirs)

	all := make([]taggedChange, 0, len(oc)+len(tc))
	for _, c := range oc {
		all = append(all, taggedChange{c, "ours"})
	}
	for _, c := range tc {
		all = append(all, taggedChange{c, "theirs"})
	}
	// 按起点排序；重叠的改动会被合并成一个簇。
	sortTagged(all)

	type cluster struct {
		start, end int
		items      []taggedChange
	}
	var clusters []cluster
	for _, iv := range all {
		if n := len(clusters); n > 0 && iv.start <= clusters[n-1].end {
			if iv.end > clusters[n-1].end {
				clusters[n-1].end = iv.end
			}
			clusters[n-1].items = append(clusters[n-1].items, iv)
			continue
		}
		clusters = append(clusters, cluster{start: iv.start, end: iv.end, items: []taggedChange{iv}})
	}

	var segs []Segment
	pos := 0
	conflictIndex := 0
	for _, cl := range clusters {
		if cl.start > pos {
			segs = append(segs, Segment{Kind: SegContext, S: pos, E: cl.start})
		}
		hasOurs, hasTheirs := false, false
		for _, it := range cl.items {
			if it.side == "ours" {
				hasOurs = true
			} else {
				hasTheirs = true
			}
		}
		oLines := applyChanges(base, oc, cl.start, cl.end)
		tLines := applyChanges(base, tc, cl.start, cl.end)

		seg := Segment{S: cl.start, E: cl.end, OursLines: oLines, Theirs: tLines}
		switch {
		case hasOurs && hasTheirs && equalLines(oLines, tLines):
			seg.Kind = SegBothEqual
		case hasOurs && hasTheirs:
			seg.Kind = SegConflict
			seg.ConflictIndex = conflictIndex
			conflictIndex++
		case hasOurs:
			seg.Kind = SegOurs
		default:
			seg.Kind = SegTheirs
		}
		segs = append(segs, seg)
		pos = cl.end
	}
	if pos < len(base) {
		segs = append(segs, Segment{Kind: SegContext, S: pos, E: len(base)})
	}
	return segs
}

// Conflicts 抽取需要决策的分段，附带 base 内容，供构造模型请求。
func Conflicts(base []string, segs []Segment) []Conflict {
	var out []Conflict
	for _, seg := range segs {
		if seg.Kind != SegConflict {
			continue
		}
		out = append(out, Conflict{Segment: seg, Base: base[seg.S:seg.E]})
	}
	return out
}

func sortTagged(items []taggedChange) {
	// 插入排序：簇数量很小（通常个位数），避免引入 sort.Slice 的闭包开销。
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && (items[j].start < items[j-1].start ||
			(items[j].start == items[j-1].start && items[j].end < items[j-1].end)); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// sideChanges 以 base 为坐标，得到 other 相对 base 的改动区间。
func sideChanges(base, other []string) []change {
	ops := diffOps(base, other)
	var out []change
	var cur *change
	bi := 0
	for _, op := range ops {
		switch op.t {
		case '=':
			if cur != nil {
				out = append(out, *cur)
				cur = nil
			}
			bi++
		case 'd':
			if cur == nil {
				cur = &change{start: bi, end: bi}
			}
			bi++
			cur.end = bi
		case 'i':
			if cur == nil {
				cur = &change{start: bi, end: bi}
			}
			cur.lines = append(cur.lines, other[op.bi])
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// diffOps 是经典 LCS 行 diff，返回相等/删除/插入序列。
// diffOps 生成 a→b 的编辑操作序列。
//
// 用 Hirschberg 线性空间 LCS：内存只有 O(len(a)+len(b))，
// 不再像原来的二维 DP 那样按行数平方占内存，因此可以处理更大的文件。
// 时间仍是 O(n*m)，由调用方的行数上限兜底。
func diffOps(a, b []string) []op {
	// 行内容先内联成整数 id：LCS 的比较从"字符串逐字节比较"退化为整数比较，
	// 大文件下这是主要的热点（10000 行约有 1 亿次比较）。
	ids := make(map[string]int, len(a)+len(b))
	ai := internLines(a, ids)
	bi := internLines(b, ids)
	pairs := lcsPairsInt(ai, bi)

	ops := make([]op, 0, len(a)+len(b))
	i, j := 0, 0
	for _, p := range pairs {
		ai, bi := p[0], p[1]
		for ; i < ai; i++ {
			ops = append(ops, op{t: 'd', ai: i})
		}
		for ; j < bi; j++ {
			ops = append(ops, op{t: 'i', bi: j})
		}
		ops = append(ops, op{t: '=', ai: ai, bi: bi})
		i, j = ai+1, bi+1
	}
	for ; i < len(a); i++ {
		ops = append(ops, op{t: 'd', ai: i})
	}
	for ; j < len(b); j++ {
		ops = append(ops, op{t: 'i', bi: j})
	}
	return ops
}

// internLines 把行内容映射成整数 id，同一个 map 保证相同内容得到相同 id。
func internLines(lines []string, ids map[string]int) []int {
	out := make([]int, len(lines))
	for i, line := range lines {
		id, ok := ids[line]
		if !ok {
			id = len(ids)
			ids[line] = id
		}
		out[i] = id
	}
	return out
}

// lcsPairs 是字符串版本，便于测试；内部先内联再走整数实现。
func lcsPairs(a, b []string) [][2]int {
	ids := make(map[string]int, len(a)+len(b))
	return lcsPairsInt(internLines(a, ids), internLines(b, ids))
}

// lcsPairsInt 返回 a、b 的一个最长公共子序列（元素为下标对），
// 采用 Hirschberg 算法：只保留两行 LCS 长度数组，空间 O(len(a)+len(b))。
func lcsPairsInt(a, b []int) [][2]int {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	if len(a) == 1 {
		for j, bv := range b {
			if bv == a[0] {
				return [][2]int{{0, j}}
			}
		}
		return nil
	}

	mid := len(a) / 2
	head := lcsLengthsRow(a[:mid], b)       // 前缀：a[:mid] 对 b 每个前缀
	tail := lcsLengthsRowSuffix(a[mid:], b) // 后缀：a[mid:] 对 b 每个后缀

	best, bestJ := -1, 0
	for j := 0; j <= len(b); j++ {
		if sum := head[j] + tail[j]; sum > best {
			best, bestJ = sum, j
		}
	}

	left := lcsPairsInt(a[:mid], b[:bestJ])
	right := lcsPairsInt(a[mid:], b[bestJ:])
	pairs := make([][2]int, 0, len(left)+len(right))
	pairs = append(pairs, left...)
	for _, p := range right {
		pairs = append(pairs, [2]int{p[0] + mid, p[1] + bestJ})
	}
	return pairs
}

// lcsLengthsRow 返回 a 对 b 每个前缀的 LCS 长度（len(b)+1 个值）。
func lcsLengthsRow(a, b []int) []int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for i := range a {
		for j := range b {
			if a[i] == b[j] {
				curr[j+1] = prev[j] + 1
			} else if prev[j+1] >= curr[j] {
				curr[j+1] = prev[j+1]
			} else {
				curr[j+1] = curr[j]
			}
		}
		prev, curr = curr, prev
	}
	return prev
}

// lcsLengthsRowSuffix 返回 a 对 b 每个后缀的 LCS 长度（下标 j 表示 b[j:]）。
func lcsLengthsRowSuffix(a, b []int) []int {
	prev := make([]int, len(b)+2)
	curr := make([]int, len(b)+2)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				curr[j] = prev[j+1] + 1
			} else if prev[j] >= curr[j+1] {
				curr[j] = prev[j]
			} else {
				curr[j] = curr[j+1]
			}
		}
		prev, curr = curr, prev
	}
	return prev
}

// applyChanges 把 changes 应用到 base[start:end]，得到该侧的结果。
func applyChanges(base []string, changes []change, start, end int) []string {
	var inner []change
	for _, c := range changes {
		if c.start >= start && c.start <= end {
			inner = append(inner, c)
		}
	}
	out := make([]string, 0, end-start)
	pos := start
	for _, c := range inner {
		for ; pos < c.start; pos++ {
			out = append(out, base[pos])
		}
		out = append(out, c.lines...)
		if c.end > pos {
			pos = c.end
		}
	}
	for ; pos < end; pos++ {
		out = append(out, base[pos])
	}
	return out
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SplitLines 把文件内容切成行；最后多余的换行不产生空行。
func SplitLines(content []byte) []string {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// JoinLines 把行数组还原成文件内容（以换行结尾）。
func JoinLines(lines []string) []byte {
	return JoinLinesEOL(lines, false)
}

// JoinLinesEOL 按指定换行风格还原文件内容：
// Windows 仓库里的 CRLF 文件如果写成 LF，会产生"整文件被改动"的 diff。
func JoinLinesEOL(lines []string, crlf bool) []byte {
	if len(lines) == 0 {
		return nil
	}
	eol := "\n"
	if crlf {
		eol = "\r\n"
	}
	return []byte(strings.Join(lines, eol) + eol)
}

// MarshalSegments 便于测试/调试时输出分段。
func MarshalSegments(segs []Segment) string {
	data, _ := json.Marshal(segs)
	return string(data)
}
