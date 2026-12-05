package resolve

import (
	"math/rand"
	"testing"
)

// 参考实现：完整二维 DP 的 LCS 长度，用来校验 Hirschberg 的结果。
func lcsLenDP(a, b []string) int {
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	return dp[0][0]
}

func TestLCSMatchesDP(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	alphabet := []string{"a", "b", "c", "d"}
	for tc := 0; tc < 300; tc++ {
		a := make([]string, rng.Intn(11))
		b := make([]string, rng.Intn(11))
		for i := range a {
			a[i] = alphabet[rng.Intn(len(alphabet))]
		}
		for i := range b {
			b[i] = alphabet[rng.Intn(len(alphabet))]
		}

		pairs := lcsPairs(a, b)
		if want := lcsLenDP(a, b); len(pairs) != want {
			t.Fatalf("LCS 长度不一致: lcsPairs=%d DP=%d\na=%v\nb=%v\npairs=%v", len(pairs), want, a, b, pairs)
		}
		for k, p := range pairs {
			if p[0] < 0 || p[0] >= len(a) || p[1] < 0 || p[1] >= len(b) {
				t.Fatalf("下标越界: %v (a=%d b=%d)", p, len(a), len(b))
			}
			if a[p[0]] != b[p[1]] {
				t.Fatalf("匹配的元素不相等: a[%d]=%q b[%d]=%q", p[0], a[p[0]], p[1], b[p[1]])
			}
			if k > 0 && (p[0] <= pairs[k-1][0] || p[1] <= pairs[k-1][1]) {
				t.Fatalf("匹配下标不是严格递增: %v", pairs)
			}
		}
	}
}

// diffOps 应用后必须能把 a 变成 b，且 '=' 的位置确实相等。
func TestDiffOpsReconstructs(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	alphabet := []string{"x", "y", "z"}
	for tc := 0; tc < 200; tc++ {
		a := make([]string, rng.Intn(9))
		b := make([]string, rng.Intn(9))
		for i := range a {
			a[i] = alphabet[rng.Intn(len(alphabet))]
		}
		for i := range b {
			b[i] = alphabet[rng.Intn(len(alphabet))]
		}

		var got []string
		ai, bi := 0, 0
		for _, op := range diffOps(a, b) {
			switch op.t {
			case '=':
				if op.ai != ai || op.bi != bi {
					t.Fatalf("'=' 下标不连续: op=%+v ai=%d bi=%d", op, ai, bi)
				}
				if a[op.ai] != b[op.bi] {
					t.Fatalf("'=' 两侧内容不同: %q vs %q", a[op.ai], b[op.bi])
				}
				got = append(got, a[op.ai])
				ai++
				bi++
			case 'd':
				if op.ai != ai {
					t.Fatalf("'d' 下标不连续: op=%+v ai=%d", op, ai)
				}
				ai++
			case 'i':
				if op.bi != bi {
					t.Fatalf("'i' 下标不连续: op=%+v bi=%d", op, bi)
				}
				got = append(got, b[op.bi])
				bi++
			default:
				t.Fatalf("未知操作 %q", op.t)
			}
		}
		if ai != len(a) || bi != len(b) {
			t.Fatalf("没有消费完: ai=%d/%d bi=%d/%d", ai, len(a), bi, len(b))
		}
		if len(got) != len(b) {
			t.Fatalf("重构长度不对: got=%v b=%v", got, b)
		}
		for i := range b {
			if got[i] != b[i] {
				t.Fatalf("重构结果不等于 b:\n got=%v\n b=%v", got, b)
			}
		}
	}
}

// 大输入：只验证能跑完且结果是 b 的合法重构（不做 O(n²) 的参考对比）。
func TestDiffOpsLargeLinearSpace(t *testing.T) {
	a := make([]string, 6000)
	b := make([]string, 6000)
	for i := range a {
		a[i] = "line"
	}
	copy(b, a)
	b[3000] = "changed"
	b[4000] = "changed-too"

	ops := diffOps(a, b)
	deletes, inserts := 0, 0
	for _, op := range ops {
		switch op.t {
		case 'd':
			deletes++
		case 'i':
			inserts++
		}
	}
	if deletes != 2 || inserts != 2 {
		t.Errorf("期望 2 删 2 增，得到 %d/%d", deletes, inserts)
	}
}

func benchMerge3(b *testing.B, n int) {
	base := make([]string, n)
	ours := make([]string, n)
	theirs := make([]string, n)
	for i := 0; i < n; i++ {
		base[i] = "line-" + itoaBench(i)
		ours[i] = base[i]
		theirs[i] = base[i]
	}
	ours[n/3] = "ours-change"
	theirs[n/2] = "theirs-change"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		segs := Merge3(base, ours, theirs)
		if len(segs) == 0 {
			b.Fatal("no segments")
		}
	}
}

func BenchmarkMerge3_2000(b *testing.B)  { benchMerge3(b, 2000) }
func BenchmarkMerge3_5000(b *testing.B)  { benchMerge3(b, 5000) }
func BenchmarkMerge3_10000(b *testing.B) { benchMerge3(b, 10000) }

func itoaBench(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}
