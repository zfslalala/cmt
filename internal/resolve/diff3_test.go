package resolve

import (
	"reflect"
	"testing"
)

func TestMerge3Kinds(t *testing.T) {
	cases := []struct {
		name   string
		base   []string
		ours   []string
		theirs []string
		want   []SegmentKind
	}{
		{
			name:   "完全相同",
			base:   []string{"a", "b", "c"},
			ours:   []string{"a", "b", "c"},
			theirs: []string{"a", "b", "c"},
			want:   []SegmentKind{SegContext},
		},
		{
			name:   "只有 ours 改",
			base:   []string{"a", "b", "c"},
			ours:   []string{"a", "B", "c"},
			theirs: []string{"a", "b", "c"},
			want:   []SegmentKind{SegContext, SegOurs, SegContext},
		},
		{
			name:   "只有 theirs 改",
			base:   []string{"a", "b", "c"},
			ours:   []string{"a", "b", "c"},
			theirs: []string{"a", "B", "c"},
			want:   []SegmentKind{SegContext, SegTheirs, SegContext},
		},
		{
			name:   "两侧改成一样的内容",
			base:   []string{"a", "b", "c"},
			ours:   []string{"a", "X", "c"},
			theirs: []string{"a", "X", "c"},
			want:   []SegmentKind{SegContext, SegBothEqual, SegContext},
		},
		{
			name:   "两侧改成不同内容",
			base:   []string{"a", "b", "c"},
			ours:   []string{"a", "X", "c"},
			theirs: []string{"a", "Y", "c"},
			want:   []SegmentKind{SegContext, SegConflict, SegContext},
		},
		{
			name:   "theirs 纯新增一段",
			base:   []string{"a", "b"},
			ours:   []string{"a", "b"},
			theirs: []string{"a", "new1", "new2", "b"},
			want:   []SegmentKind{SegContext, SegTheirs, SegContext},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			segs := Merge3(tc.base, tc.ours, tc.theirs)
			var got []SegmentKind
			for _, s := range segs {
				got = append(got, s.Kind)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("分段类型 = %v, want %v（segs=%s）", got, tc.want, MarshalSegments(segs))
			}
		})
	}
}

func TestMerge3ConflictContentAndIndex(t *testing.T) {
	base := []string{"a", "b", "c", "d", "e"}
	ours := []string{"a", "X", "c", "d", "W"}
	theirs := []string{"a", "Y", "c", "d", "Z"}

	segs := Merge3(base, ours, theirs)
	conflicts := Conflicts(base, segs)
	if len(conflicts) != 2 {
		t.Fatalf("冲突块数 = %d, want 2（segs=%s）", len(conflicts), MarshalSegments(segs))
	}
	if got := conflicts[0].OursLines; !reflect.DeepEqual(got, []string{"X"}) {
		t.Errorf("冲突 1 ours = %v", got)
	}
	if got := conflicts[0].Theirs; !reflect.DeepEqual(got, []string{"Y"}) {
		t.Errorf("冲突 1 theirs = %v", got)
	}
	if got := conflicts[0].Base; !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("冲突 1 base = %v", got)
	}
	if conflicts[0].ConflictIndex != 0 || conflicts[1].ConflictIndex != 1 {
		t.Errorf("冲突序号 = %d,%d", conflicts[0].ConflictIndex, conflicts[1].ConflictIndex)
	}
}

func TestMerge3AdjacentChangesBecomeOneConflict(t *testing.T) {
	// ours 在第 1 行插入、theirs 删掉第 2 行：改动挨着，应合并成同一个冲突簇。
	base := []string{"keep", "drop-me", "tail"}
	ours := []string{"keep", "added", "drop-me", "tail"}
	theirs := []string{"keep", "tail"}

	segs := Merge3(base, ours, theirs)
	conflictCount := 0
	for _, s := range segs {
		if s.Kind == SegConflict {
			conflictCount++
		}
	}
	if conflictCount != 1 {
		t.Fatalf("相邻改动应合并为 1 个冲突，实际 %d（segs=%s）", conflictCount, MarshalSegments(segs))
	}
}

func TestSplitJoinLines(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"空文件", "", nil},
		{"单行带换行", "a\n", []string{"a"}},
		{"多行", "a\nb\n", []string{"a", "b"}},
		{"CRLF", "a\r\nb\r\n", []string{"a", "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SplitLines([]byte(tc.in)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("SplitLines(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}

	if got := string(JoinLines([]string{"a", "b"})); got != "a\nb\n" {
		t.Errorf("JoinLines = %q", got)
	}
}

func TestParseResolutions(t *testing.T) {
	text := "```json\n{\"resolutions\":[" +
		"{\"id\":\"0#0\",\"lines\":[\"merged\"],\"unresolved\":false}," +
		"{\"id\":\"0#1\",\"lines\":[],\"unresolved\":true}," +
		"{\"id\":\"1#0\",\"lines\":[\"<<<<<<< ours\",\"x\"],\"unresolved\":false}" +
		"]}\n```"
	got, err := parseResolutions(text)
	if err != nil {
		t.Fatalf("parseResolutions error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("应只保留 1 条有效结果（弃权与含冲突标记的都丢弃），实际 %d: %v", len(got), got)
	}
	if want := []string{"merged"}; !reflect.DeepEqual(got["0#0"], want) {
		t.Errorf("0#0 = %v, want %v", got["0#0"], want)
	}
}

func TestParseResolutionsRejectsGarbage(t *testing.T) {
	if _, err := parseResolutions("模型只说了些废话"); err == nil {
		t.Fatal("没有 JSON 时应报错")
	}
}
