package quota

import (
	"testing"
	"time"
)

func TestParseAgyUsageJSON(t *testing.T) {
	data := []byte(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
{"name":"Gemini Models","buckets":[
 {"id":"gemini-weekly","window":"weekly","remaining_fraction":0.32,"reset_time":"2026-12-13T02:12:25Z"},
 {"id":"gemini-5h","window":"5h","remaining_fraction":1,"reset_time":"2026-12-10T16:47:03Z"}]},
{"name":"Claude and GPT models","buckets":[
 {"id":"3p-weekly","window":"weekly","remaining_fraction":0.5},
 {"id":"3p-5h","window":"5h"}]}]}}}`)
	res, err := ParseUsageJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Bucket{
		GroupGemini + " 7d":    {UsedPercent: 68, ResetAt: time.Date(2026, 12, 13, 2, 12, 25, 0, time.UTC)},
		GroupGemini:            {UsedPercent: 0, ResetAt: time.Date(2026, 12, 10, 16, 47, 3, 0, time.UTC)},
		GroupClaudeGPT + " 7d": {UsedPercent: 50}, // 缺 reset_time：零值
		// 缺 remaining_fraction 的 3p-5h 视为未知，不产出键，不能当成 0 或 100%
	}
	if len(res.Groups) != len(want) {
		t.Fatalf("Groups = %+v，期望 %+v", res.Groups, want)
	}
	for k, w := range want {
		g, ok := res.Groups[k]
		if !ok || g.UsedPercent < w.UsedPercent-1e-9 || g.UsedPercent > w.UsedPercent+1e-9 || !g.ResetAt.Equal(w.ResetAt) {
			t.Errorf("Groups[%q] = %+v (ok=%v)，期望 %+v", k, g, ok, w)
		}
	}
	for _, bad := range []string{
		`not json`,
		`{"status":"ERROR","command":{"data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"data":{"groups":[]}}}`,
	} {
		if _, err := ParseUsageJSON([]byte(bad)); err == nil {
			t.Errorf("ParseUsageJSON(%q) 应报错", bad)
		}
	}
}
