package reviewfunnel

import (
	"testing"
	"unicode"

	"mcode/internal/reviewcheck"
)

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// TestModelFacingTextIsEnglish 验证 L1 的原因与疑点、批量解析错误、L2 提示词都是英文，
// 它们会进入给主代理的汇报或审查模型的输入。
func TestModelFacingTextIsEnglish(t *testing.T) {
	small := L1Input{Changes: []Change{change("internal/a.go")}, Added: 1, Deleted: 1, Scope: knownScope("internal/a.go"), MaxLines: 40}
	hard := small
	hard.Scope = reviewcheck.Scope{Known: true, Allowed: map[string]struct{}{"internal/a.go": {}}, Hard: []string{"internal/b.go"}, Soft: []string{"README.md"}}
	over := small
	over.Added = 100
	noScope := small
	noScope.Scope = reviewcheck.Scope{}
	lineRuleOff := small
	lineRuleOff.MaxLines = 0
	inputs := map[string]L1Input{
		"empty":         {MaxLines: 40},
		"plan":          {Changes: []Change{change("docs/superpowers/plans/x.md")}, MaxLines: 40},
		"docs":          {Changes: []Change{change("README.md")}, MaxLines: 40},
		"tests":         {Changes: []Change{change("internal/a_test.go")}, MaxLines: 40},
		"docsAndTests":  {Changes: []Change{change("README.md"), change("internal/a_test.go")}, MaxLines: 40},
		"sensitive":     {Changes: []Change{change("go.mod")}, Scope: knownScope("go.mod"), MaxLines: 40},
		"small":         small,
		"hardOutOfRule": hard,
		"overThreshold": over,
		"unknownScope":  noScope,
		"lineRuleOff":   lineRuleOff,
	}
	for name, in := range inputs {
		decision, _ := DecideL1(in)
		for _, text := range append([]string{decision.Reason}, decision.Concerns...) {
			if hasHan(text) {
				t.Errorf("L1 %s: model-facing text has Han characters: %q", name, text)
			}
		}
	}

	if _, _, err := ParseBatch("no json here", []int{0}); err == nil || hasHan(err.Error()) {
		t.Errorf("ParseBatch error should be English, got %v", err)
	}

	prompt, _ := BuildPrompt([]L2Request{{Index: 0, Name: "alpha", Brief: "brief", Diff: makeFileDiff("internal/a.go", 3)}}, DefaultBudget())
	if hasHan(prompt) {
		t.Errorf("L2 prompt has Han characters:\n%s", prompt)
	}
	if preamble := BuildReworkPreamble(ReworkInput{PreviousReason: "reason", Delta: "d", OldPatchPath: "/tmp/x.patch"}); hasHan(preamble) {
		t.Errorf("rework preamble has Han characters:\n%s", preamble)
	}
}
