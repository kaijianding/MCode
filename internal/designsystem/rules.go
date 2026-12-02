package designsystem

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// conditionSignals 对应 reasoning_contract.CONDITION_SIGNALS：条件 -> 小写 query 中的英文触发词。
var conditionSignals = map[string][]string{
	"if_booking":            {"booking", "appointment", "calendar"},
	"if_boutique":           {"boutique"},
	"if_casual":             {"casual", "playful"},
	"if_checkout":           {"checkout", "payment", "purchase"},
	"if_children":           {"child", "children", "kids"},
	"if_collaboration":      {"collaboration", "multiplayer", "co-edit"},
	"if_competitive":        {"competitive", "leaderboard"},
	"if_content_focused":    {"content", "article", "reading", "documentation"},
	"if_conversion_focused": {"conversion", "sales", "signup", "purchase"},
	"if_creative_field":     {"creative", "artist", "portfolio"},
	"if_crop_focused":       {"crop", "farm", "agriculture"},
	"if_dashboard":          {"dashboard", "operations", "monitoring"},
	"if_data_heavy":         {"data heavy", "data-heavy", "analytics", "large dataset"},
	"if_delivery":           {"delivery", "courier", "shipping"},
	"if_discovery_focused":  {"discover", "discovery", "browse", "directory"},
	"if_engagement_metric":  {"engagement", "retention", "contribution"},
	"if_experience_focused": {"experience", "immersive", "journey"},
	"if_gamification":       {"gamification", "badges", "streak"},
	"if_health":             {"health", "medical", "patient"},
	"if_hero_needed":        {"hero", "showcase", "launch"},
	"if_large_dataset":      {"large dataset", "thousands", "millions"},
	"if_light_mode_needed":  {"light mode", "light theme"},
	"if_low_performance":    {"low performance", "low-end", "slow device"},
	"if_luxury":             {"luxury", "premium", "high-end"},
	"if_medication":         {"medication", "medicine", "prescription"},
	"if_meditation":         {"meditation", "breathing", "mindfulness"},
	"if_minimal_portfolio":  {"minimal portfolio", "simple portfolio"},
	"if_mobile":             {"mobile", "phone", "tablet", "ios", "android"},
	"if_personalized":       {"personalized", "personalised", "recommendation"},
	"if_pre_launch":         {"pre-launch", "prelaunch", "coming soon", "waitlist"},
	"if_salary_focused":     {"salary", "compensation", "pay range"},
	"if_team_collaboration": {"team collaboration", "team workspace"},
	"if_trust_needed":       {"trust", "secure", "verified", "authority"},
	"if_ux_focused":         {"ux", "usability", "accessibility", "accessible"},
	"if_video_ready":        {"video ready", "product video", "demo video"},
}

var tokenRE = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type rule struct {
	condition string
	actions   []string
}

// parseRules 按出现顺序解析 Decision_Rules（JSON 对象，条件 -> 动作数组）；未知条件、重复键或非法动作返回错误。
func parseRules(raw string) ([]rule, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("decision rules must be a JSON object")
	}
	var rules []rule
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		cond, _ := tok.(string)
		if _, ok := conditionSignals[cond]; !ok && cond != "must_have" {
			return nil, fmt.Errorf("unknown decision-rule condition: %s", cond)
		}
		if seen[cond] {
			return nil, fmt.Errorf("duplicate decision-rule key: %s", cond)
		}
		seen[cond] = true
		var actions []string
		if err := dec.Decode(&actions); err != nil || len(actions) == 0 {
			return nil, fmt.Errorf("%s must map to a non-empty action array", cond)
		}
		for _, a := range actions {
			if err := validateAction(a); err != nil {
				return nil, err
			}
		}
		rules = append(rules, rule{cond, actions})
	}
	if _, err := dec.Token(); err != nil || dec.More() {
		return nil, fmt.Errorf("invalid decision-rule JSON")
	}
	return rules, nil
}

func validateAction(a string) error {
	prefix, value, ok := strings.Cut(a, ":")
	switch {
	case !ok:
		return fmt.Errorf("action must use a known prefix: %s", a)
	case prefix == "constraint" || prefix == "style":
		if !tokenRE.MatchString(value) {
			return fmt.Errorf("invalid %s action value: %s", prefix, value)
		}
	case prefix == "pattern":
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("pattern action must name a pattern")
		}
	case prefix == "mode":
		if value != "dark" && value != "light" {
			return fmt.Errorf("mode action must be dark or light")
		}
	default:
		return fmt.Errorf("unknown decision-rule action: %s", a)
	}
	return nil
}

type applied struct {
	activated             []string // 触发的条件，按规则出现顺序
	styleIDs, constraints []string
	pattern, mode         string
}

// applyRules 对应 reasoning_contract.apply_decision_rules：must_have 恒生效，其余按触发词在 query 中的词边界匹配；
// pattern 与 mode 以后触发者为准，style 与 constraint 去重后按顺序累加。
func applyRules(rules []rule, query string) applied {
	q := strings.ToLower(query)
	var out applied
	add := func(list *[]string, v string) {
		for _, x := range *list {
			if x == v {
				return
			}
		}
		*list = append(*list, v)
	}
	for _, r := range rules {
		active := r.condition == "must_have"
		for _, s := range conditionSignals[r.condition] {
			active = active || containsPhrase(q, s)
		}
		if !active {
			continue
		}
		out.activated = append(out.activated, r.condition)
		for _, a := range r.actions {
			prefix, value, _ := strings.Cut(a, ":")
			switch prefix {
			case "style":
				add(&out.styleIDs, value)
			case "constraint":
				add(&out.constraints, value)
			case "pattern":
				out.pattern = value
			case "mode":
				out.mode = value
			}
		}
	}
	return out
}
