package mcodeui

import "testing"

func TestRevealBaselineSkipsEmptyIDAndStripsFence(t *testing.T) {
	fenced := "前文\n```swarm\n{\"a\":1}\n```\n后文"
	msgs := []Message{
		{ID: "", Role: "assistant", Text: "无 ID"},
		{ID: "a", Role: "assistant", Text: fenced},
		{ID: "r", Role: "assistant", Kind: "reasoning", Text: fenced},
		{ID: "u", Role: "user", Text: fenced},
	}
	got := revealBaseline(msgs)

	if len(got) != 3 {
		t.Fatalf("want 3 entries (empty ID skipped), got %d", len(got))
	}
	if want := len(stripSwarmFence(fenced)); want == len(fenced) || got["a"].shown != want {
		t.Fatalf("assistant shown = %d, want stripped length %d (raw %d)", got["a"].shown, want, len(fenced))
	}
	for _, id := range []string{"r", "u"} {
		if got[id].shown != len(fenced) {
			t.Fatalf("%s shown = %d, want raw length %d", id, got[id].shown, len(fenced))
		}
	}
	for id, st := range got {
		if st.streaming {
			t.Fatalf("%s streaming = true, want false", id)
		}
	}
}
