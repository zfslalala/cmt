package resolve

import "testing"

func TestBuildPayloadCapsHugeFiles(t *testing.T) {
	small := &FileState{
		Path: "small.go", Lang: "Go",
		Base: []string{"a"}, Ours: []string{"b"}, Theirs: []string{"c"},
		Segs: []Segment{{Kind: SegConflict, S: 0, E: 1, OursLines: []string{"b"}, Theirs: []string{"c"}}},
	}
	bigLines := make([]string, 3000)
	for i := range bigLines {
		bigLines[i] = "line"
	}
	big := &FileState{
		Path: "big.go", Lang: "Go",
		Base: bigLines, Ours: bigLines, Theirs: bigLines,
		Segs: []Segment{{Kind: SegConflict, S: 0, E: 1, OursLines: []string{"x"}, Theirs: []string{"y"}}},
	}

	out := buildPayload([]*FileState{small, big}, true)
	if len(out) != 2 {
		t.Fatalf("payload 文件数 = %d", len(out))
	}
	if len(out[0].FileBase) == 0 || len(out[0].FileOurs) == 0 {
		t.Errorf("小文件应带整份内容")
	}
	if len(out[1].FileBase) != 0 || len(out[1].FileOurs) != 0 || len(out[1].FileTheirs) != 0 {
		t.Errorf("超长文件不应带整份内容（否则请求会过大）")
	}
	if len(out[1].Conflicts) != 1 {
		t.Errorf("超长文件仍应带冲突块: %+v", out[1].Conflicts)
	}
}
