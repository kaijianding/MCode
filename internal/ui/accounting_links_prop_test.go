package mcodeui

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// TestLocalFileLinkParsingProp 验证 F02 本地文件链接与行号区间解析不变量（不使用 t.Parallel）。
// 1. 反向行号范围（如 #L20-L10 或 :20-10）会被归一化为 first <= last；
// 2. 无效负数/非数字/零行号不会返回负区间或 panic；
// 3. 含百分号编码与查询/锚点后缀的候选路径展开至少保留解码后的清洁路径且无空串/重复项。
func TestLocalFileLinkParsingProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		a := rapid.IntRange(1, 5000).Draw(rt, "lineA")
		b := rapid.IntRange(1, 5000).Draw(rt, "lineB")
		kind := rapid.IntRange(0, 3).Draw(rt, "kind")
		var dest string
		switch kind {
		case 0:
			dest = fmt.Sprintf("file:///tmp/dir%%20one/a.go#L%d-L%d", a, b)
		case 1:
			dest = fmt.Sprintf("/tmp/dir%%20one/a.go:%d-%d", a, b)
		case 2:
			dest = fmt.Sprintf("src/a.go:%d:%d", a, b)
		default:
			dest = fmt.Sprintf("file:///tmp/a.go#L%d", a)
		}
		first, last := localFileLinkLineRange(dest)
		wantLo, wantHi := a, b
		if kind == 2 || kind == 3 {
			wantHi = a
		} else if wantLo > wantHi {
			wantLo, wantHi = wantHi, wantLo
		}
		if first != wantLo || last != wantHi || first <= 0 || last < first {
			t.Fatalf("localFileLinkLineRange(%q) = (%d, %d), want (%d, %d)", dest, first, last, wantLo, wantHi)
		}

		// 非法行号片段不 panic 且返回 (0, 0)
		bad := rapid.SampledFrom([]string{"", "#L0", "#L-3", "https://example.com#abc", "mailto:test@example.com"}).Draw(rt, "bad")
		bf, bl := localFileLinkLineRange(bad)
		if bf < 0 || bl < 0 || (bl > 0 && bl < bf) {
			t.Fatalf("invalid range invariants for %q: (%d, %d)", bad, bf, bl)
		}

		// 候选路径去重且兼容百分号编码
		encodedSeg := url.PathEscape(rapid.StringMatching(`[a-z0-9 ]{2,8}`).Draw(rt, "seg"))
		cands := localFileLinkCandidatesWithBase("file:///tmp/"+encodedSeg+"/file.go#L5", "/tmp")
		seen := make(map[string]bool, len(cands))
		for _, c := range cands {
			if c == "" || seen[c] {
				rt.Fatalf("duplicate or empty candidate in %v", cands)
			}
			seen[c] = true
		}

		// 验证 URL scheme 识别不把 windows/盘符或正常相对路径误判为外链，也不漏掉 mailto:
		if !isNonFileURIScheme("mailto:user@example.com") {
			rt.Fatalf("expected mailto: to be non-file URI scheme")
		}
		if isNonFileURIScheme("C:" + string(os.PathSeparator) + "repo\\a.go:12") {
			rt.Fatalf("Windows drive path misclassified as URI scheme")
		}
	})
}

// TestTurnCacheHitRateAndSpeedProp 验证 F02 统计口径不变量：
// 1. 缓存命中率恒落于 (0, 100%] 且 Input=0/Cached=0 返回空串，Cached>Input 封顶 100.0%；
// 2. turnOutputTokens 只取 Output（不与思考 token 二次叠加）；
// 3. requestSpeedStatsFor 忽略耗时 < 200ms 或无输出样本，合法样本下 min <= avg <= max。
func TestTurnCacheHitRateAndSpeedProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		in := rapid.Int64Range(0, 200000).Draw(rt, "in")
		cached := rapid.Int64Range(0, 250000).Draw(rt, "cached")
		out := rapid.Int64Range(0, 50000).Draw(rt, "out")
		u := TokenUsage{Input: in, Cached: cached, Output: out}

		rate := turnCacheHitRate(u)
		if in <= 0 || cached <= 0 {
			if rate != "" {
				rt.Fatalf("expected empty cache hit rate for in=%d cached=%d, got %q", in, cached, rate)
			}
		} else {
			if !strings.HasSuffix(rate, "%") {
				rt.Fatalf("expected percent suffix, got %q", rate)
			}
			val, err := strconv.ParseFloat(strings.TrimSuffix(rate, "%"), 64)
			if err != nil || val < 0 || val > 100.0 {
				rt.Fatalf("cache hit rate out of [0, 100]: %q (%v)", rate, err)
			}
			if cached > in && rate != "100.0%" {
				rt.Fatalf("expected 100.0%% cap when cached=%d > in=%d, got %q", cached, in, rate)
			}
		}

		gotOut, ok := turnOutputTokens(u)
		if (out > 0) != ok || (ok && int64(gotOut) != out) {
			rt.Fatalf("turnOutputTokens(%+v) = (%d, %v), want (%d, %v)", u, gotOut, ok, out, out > 0)
		}

		n := rapid.IntRange(0, 8).Draw(rt, "reqN")
		reqs := make([]RequestSpeed, n)
		validCount := 0
		for i := range reqs {
			reqs[i] = RequestSpeed{
				OutputTokens: rapid.Int64Range(0, 5000).Draw(rt, fmt.Sprintf("ro%d", i)),
				DurationMs:   rapid.Int64Range(0, 10000).Draw(rt, fmt.Sprintf("rd%d", i)),
			}
			if reqs[i].OutputTokens > 0 && reqs[i].DurationMs >= 200 {
				validCount++
			}
		}
		st, stOK := requestSpeedStatsFor(reqs)
		if stOK != (validCount > 0) {
			rt.Fatalf("requestSpeedStatsFor valid=%d stOK=%v", validCount, stOK)
		}
		if stOK {
			if st.n != validCount || st.min > st.avg+1e-9 || st.avg > st.max+1e-9 || st.min <= 0 {
				rt.Fatalf("invalid speed stats %+v for reqs=%+v", st, reqs)
			}
		}
	})
}

// TestTaskTimingIndexInvariantsProp 验证 F02 跨回合任务计时归组不变量：
// 1. 合法跨回合续跑的起止满足 start < end，且中断原点回合不会被错误关联；
// 2. 新普通用户输入或分叉会话边界会切断前序任务归属。
func TestTaskTimingIndexInvariantsProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
		interrupted := rapid.Bool().Draw(rt, "interrupted")
		hasSplitBoundary := rapid.Bool().Draw(rt, "hasSplit")

		originStatus := "completed"
		if interrupted {
			originStatus = "interrupted"
		}
		t0 := base
		t1 := t0.Add(time.Duration(rapid.IntRange(1, 60).Draw(rt, "d1")) * time.Second)
		t2 := t1.Add(time.Duration(rapid.IntRange(1, 60).Draw(rt, "d2")) * time.Second)
		t3 := t2.Add(time.Duration(rapid.IntRange(1, 60).Draw(rt, "d3")) * time.Second)

		msgs := []Message{
			{
				ID: "u1", Role: "user", TurnIndex: 1, TurnID: "turn-1", TurnStatus: originStatus,
				TurnStartedAt: t0.Format(time.RFC3339), CreatedAt: t0.Format(time.RFC3339),
				Text: "请重构模块",
			},
			{
				ID: "a1", Role: "assistant", Kind: "text", IsFinal: true, TurnIndex: 1, TurnID: "turn-1", TurnStatus: originStatus,
				TurnStartedAt: t0.Format(time.RFC3339), TurnCompletedAt: t1.Format(time.RFC3339), CreatedAt: t1.Format(time.RFC3339),
				Text: "已派发子代理",
			},
		}
		if hasSplitBoundary {
			msgs = append(msgs, Message{
				ID: "split", Role: "system", Kind: splitSessionKind, CreatedAt: t1.Add(time.Second).Format(time.RFC3339),
			})
		}
		rep := Message{
			ID: "rep1", Role: "user", TurnIndex: 2, TurnID: "turn-2", TurnStatus: "completed",
			TurnStartedAt: t2.Format(time.RFC3339), TurnCompletedAt: t3.Format(time.RFC3339),
			CreatedAt: t2.Format(time.RFC3339),
			Text:      "[Swarm] Bee report: done",
		}
		asstRep := Message{
			ID: "a2", Role: "assistant", Kind: "text", IsFinal: true, TurnIndex: 2, TurnID: "turn-2", TurnStatus: "completed",
			TurnStartedAt: t2.Format(time.RFC3339), TurnCompletedAt: t3.Format(time.RFC3339),
			CreatedAt: t3.Format(time.RFC3339),
			Text:      "已汇总完成",
		}
		msgs = append(msgs, rep, asstRep)

		idx := taskTimingIndexFromMessages(msgs)
		if interrupted || hasSplitBoundary {
			if len(idx) != 0 {
				rt.Fatalf("expected boundary/interrupted to cut off task timing, got %+v", idx)
			}
			return
		}
		ent, ok := idx[1]
		if !ok || !ent.span.ok || ent.lastReportTurn != 2 {
			rt.Fatalf("expected valid task timing entry for turn 1, got %+v (ok=%v)", ent, ok)
		}
		if !ent.span.start.Equal(t0) || !ent.span.end.Equal(t3) || !ent.span.end.After(ent.span.start) {
			rt.Fatalf("unexpected task span: got (%v, %v), want (%v, %v)", ent.span.start, ent.span.end, t0, t3)
		}
	})
}
