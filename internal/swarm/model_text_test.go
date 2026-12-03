package swarm

import (
	"errors"
	"strings"
	"testing"
	"unicode"

	"mcode/internal/config"
)

func modelTextHasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// TestModelFacingTextIsEnglish 验证发给 bee 与主代理的指令文本不含汉字（末尾的回复语言提醒除外）。
func TestModelFacingTextIsEnglish(t *testing.T) {
	t.Parallel()
	d := Delegation{Task: "T", Prompt: "P", Acceptance: []string{"go test -run Foo ./..."}}
	plain := Delegation{Task: "T", Prompt: "P"}
	configs := map[string]BeeConfig{
		"readOnly":   {ReadOnly: true, SystemPrompt: "Answer questions."},
		"writePaths": {WritePaths: []string{"docs/plans/**", "notes/*.md"}},
		"default":    {},
		"interactive": {
			Interactive: true,
		},
	}
	for name, cfg := range configs {
		for _, del := range []Delegation{d, plain} {
			prompt := beePrompt("Aspen", del, cfg, false)
			if !strings.HasSuffix(prompt, config.ReplyLanguageReminderZh) {
				t.Fatalf("%s: prompt should end with the reply-language line", name)
			}
			body := strings.TrimSuffix(prompt, config.ReplyLanguageReminderZh)
			if modelTextHasHan(body) {
				t.Errorf("%s: bee prompt has Han characters outside the reply-language line:\n%s", name, body)
			}
		}
	}
	if modelTextHasHan(beeRecallHeader) {
		t.Errorf("beeRecallHeader has Han characters: %q", beeRecallHeader)
	}

	texts := map[string]string{
		"keepalive":       keepaliveNotice,
		"resumeAfterErr":  resumeAfterErrorPrompt,
		"missingReport":   missingReportPrompt,
		"restartResume":   restartResumePrompt + restartOriginalTaskPrompt,
		"finalizeDesign":  buildFinalizeDesignPrompt([]DesignChoice{{Question: "Header", Option: "Left", Recommended: true}}, "keep search"),
		"designRelay":     designBeeMessagePrefix,
		"conflict":        conflictResolutionPrompt("a.go, b.go", "task"),
		"handoff":         handoffPrompt("was interrupted by an MCode restart", []string{"a.go"}, "last output", "task"),
		"forwardQuestion": BuildForwardQuestionMessage("Aria", "bee-1", "req-1", []ForwardQuestion{{ID: "q1", Prompt: "Which?", Choices: []string{"A", "B"}}}),
		"autoForward":     BuildAutoForwardQuestionMessage("Aria", "bee-1", "req-1", 90e9, []ForwardQuestion{{ID: "q1", Prompt: "Which?"}}),
		"acceptanceBad":   AcceptanceRejection(Delegation{Task: "T", Prompt: "P", Acceptance: []string{"grep -q foo a.go"}}),
		"acceptanceNoRun": AcceptanceRejection(Delegation{Task: "T", Prompt: "P", Acceptance: []string{"go test ./internal/x/"}}),
		"acceptanceTO":    AcceptanceRejection(Delegation{Task: "T", Prompt: "P", Acceptance: []string{"timeout 10 go test -run X ./p"}}),
		"budgetDuration":  formatBudgetDurationEn(150 * 60e9),
		"errMaxRounds":    ErrMaxRounds.Error(),
		"errBeeBudget":    ErrBeeBudget.Error(),
		"errDelegBudget":  ErrDelegationBudget.Error(),
		"errTimeout":      ErrRequestTimeout.Error(),
		"errDisabled":     ErrSwarmDisabled.Error(),
	}
	for name, text := range texts {
		if text == "" || modelTextHasHan(text) {
			t.Errorf("%s: want non-empty English text, got %q", name, text)
		}
	}

	for _, body := range []string{"", "[1, 2", `{"x":1}`, `[{"x":1}]`, "123"} {
		_, found, err := ParseDelegations("```swarm\n" + body + "\n```")
		if found && err != nil && modelTextHasHan(err.Error()) {
			t.Errorf("ParseDelegations(%q) error has Han characters: %v", body, err)
		}
	}
	if _, _, err := ParseDelegations("```swarm\n{bad\n```"); err == nil || !errors.Is(err, ErrBadDelegationBlock) || modelTextHasHan(err.Error()) {
		t.Errorf("bad block error should be English, got %v", err)
	}

	_, notes := ResolveBeeConfig(ResolveInput{
		Delegation:  Delegation{Prompt: "P", Tier: "nope"},
		Tiers:       []Tier{{ID: "edit"}},
		DefaultTier: "edit",
	})
	_, profileNotes := ResolveBeeConfig(ResolveInput{Delegation: Delegation{Prompt: "P", Tier: "nope"}})
	for _, note := range append(notes, profileNotes...) {
		if modelTextHasHan(note) {
			t.Errorf("resolve note has Han characters: %q", note)
		}
	}
	if len(notes) == 0 || len(profileNotes) == 0 {
		t.Errorf("expected notes for an unknown tier, got %v and %v", notes, profileNotes)
	}
}

// TestBeePromptReplyLanguage 验证 bee 提示词末尾按语言放回复语言提醒，且自定义档位的中文系统提示词原样透传。
func TestBeePromptReplyLanguage(t *testing.T) {
	t.Parallel()
	d := Delegation{Task: "T", Prompt: "P"}
	if got := beePrompt("Aspen", d, BeeConfig{}, false); !strings.HasSuffix(got, "\n\n"+config.ReplyLanguageReminderZh) {
		t.Errorf("en=false: prompt should end with the Chinese reminder:\n%s", got)
	}
	if got := beePrompt("Aspen", d, BeeConfig{}, true); !strings.HasSuffix(got, "\n\n"+config.ReplyLanguageReminderEn) {
		t.Errorf("en=true: prompt should end with the English reminder:\n%s", got)
	}

	custom := Tier{ID: "edit", Name: "Edit", Description: "自定义说明", SystemPrompt: "  自定义中文系统提示词  "}
	cfg, _ := ResolveBeeConfig(ResolveInput{Delegation: Delegation{Prompt: "P", Tier: "edit"}, Tiers: []Tier{custom}, DefaultTier: "edit"})
	if cfg.SystemPrompt != "自定义中文系统提示词" {
		t.Fatalf("customized tier prompt should pass through unchanged, got %q", cfg.SystemPrompt)
	}
	if got := beePrompt("Aspen", d, cfg, true); !strings.Contains(got, "## Tier requirements\n自定义中文系统提示词\n\n## How to work") {
		t.Errorf("customized Chinese tier text missing from the prompt:\n%s", got)
	}

	var def config.SwarmTier
	for _, tier := range config.DefaultSwarmTiers() {
		if tier.ID == "edit" {
			def = tier
		}
	}
	builtin := Tier{ID: def.ID, Name: def.Name, Description: def.Description, SystemPrompt: def.SystemPrompt}
	cfg, _ = ResolveBeeConfig(ResolveInput{Delegation: Delegation{Prompt: "P", Tier: "edit"}, Tiers: []Tier{builtin}, DefaultTier: "edit"})
	if _, want := def.PromptTexts(); cfg.SystemPrompt != want || modelTextHasHan(cfg.SystemPrompt) {
		t.Errorf("unmodified built-in tier should use the English text, got %q", cfg.SystemPrompt)
	}
	if section := TierPromptSection([]Tier{builtin}, "edit", nil); modelTextHasHan(section) {
		t.Errorf("built-in tier line should use the English description:\n%s", section)
	}
}
