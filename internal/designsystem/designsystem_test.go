package designsystem

import (
	"reflect"
	"strings"
	"sync"
	"testing"

	"mcode/internal/builtinskills"
)

func readTable(t *testing.T, name string) []row {
	t.Helper()
	fsys, err := builtinskills.DesignData()
	if err != nil {
		t.Fatalf("DesignData: %v", err)
	}
	rows, err := readCSV(fsys, name)
	if err != nil {
		t.Fatalf("readCSV(%s): %v", name, err)
	}
	return rows
}

func mustData(t *testing.T) *data {
	t.Helper()
	d, err := loadData()
	if err != nil {
		t.Fatalf("loadData: %v", err)
	}
	return d
}

func mustGenerate(t *testing.T, query, mode string) Result {
	t.Helper()
	r, err := Generate(query, mode)
	if err != nil {
		t.Fatalf("Generate(%q, %q): %v", query, mode, err)
	}
	return r
}

// ---- 分词（test_core.py TestTokenizer）----

func TestTokenizeKeepsShortDomainTerms(t *testing.T) {
	got := tokenize("UI and UX design with 3D and AI")
	for _, want := range []string{"ui", "ux", "3d", "ai"} {
		if !contains(got, want) {
			t.Errorf("tokenize 丢了 %q: %v", want, got)
		}
	}
}

func TestTokenizeStopwords(t *testing.T) {
	got := tokenize("this is for the team to do")
	for _, sw := range []string{"is", "for", "the", "to", "do"} {
		if contains(got, sw) {
			t.Errorf("停用词 %q 未过滤: %v", sw, got)
		}
	}
}

func TestTokenizeSynonyms(t *testing.T) {
	if a, b := tokenize("e-commerce store"), tokenize("ecommerce store"); !reflect.DeepEqual(a, b) {
		t.Errorf("e-commerce: %v != %v", a, b)
	}
	if a, b := tokenize("dark-mode toggle"), tokenize("dark toggle"); !reflect.DeepEqual(a, b) {
		t.Errorf("dark-mode: %v != %v", a, b)
	}
	got := tokenize("nav navigation navbar")
	for _, want := range []string{"navigation", "navbar"} {
		if !contains(got, want) {
			t.Errorf("nav 归一破坏了 %q: %v", want, got)
		}
	}
	for _, bad := range []string{"navigationigation", "navigationbar"} {
		if contains(got, bad) {
			t.Errorf("nav 归一没有按词边界: %v", got)
		}
	}
	got = tokenize("colour, organisation; behaviour customisation")
	for _, want := range []string{"color", "organization", "behavior", "customization"} {
		if !contains(got, want) {
			t.Errorf("英式拼写 %q 未归一: %v", want, got)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ---- 数据契约（test_data_contracts.py）----

func TestKnownProductSetsMatchExactly(t *testing.T) {
	products, colors, reasoningRows := readTable(t, "products.csv"), readTable(t, "colors.csv"), readTable(t, "ui-reasoning.csv")
	if len(products) != 194 || len(colors) != 194 || len(reasoningRows) != 194 {
		t.Fatalf("行数 = %d/%d/%d，期望 194/194/194", len(products), len(colors), len(reasoningRows))
	}
	set := func(rows []row, col string) map[string]bool {
		m := map[string]bool{}
		for _, r := range rows {
			m[r[col]] = true
		}
		return m
	}
	p, c, r := set(products, "Product Type"), set(colors, "Product Type"), set(reasoningRows, "UI_Category")
	if len(p) != 194 || !reflect.DeepEqual(p, c) || !reflect.DeepEqual(p, r) {
		t.Fatalf("产品类型在 products/colors/ui-reasoning 之间不一致")
	}
}

func TestDecisionRulesParseForEveryCategory(t *testing.T) {
	for _, r := range readTable(t, "ui-reasoning.csv") {
		if _, err := parseRules(r["Decision_Rules"]); err != nil {
			t.Errorf("%s: %v", r["UI_Category"], err)
		}
	}
}

func TestDecisionRulesFailClosed(t *testing.T) {
	for _, raw := range []string{
		`{"must_have":["constraint:first"],"must_have":["constraint:second"]}`,
		`{"if_not_supported":["constraint:test"]}`,
		`{"must_have":["execute:arbitrary"]}`,
		`{"must_have":[["constraint:nested"]]}`,
		`{"must_have":[{"constraint":"nested"}]}`,
		`{"must_have":[]}`,
		`{"must_have":["mode:blue"]}`,
		`{"must_have":["constraint:Not Kebab"]}`,
		`[]`,
	} {
		if _, err := parseRules(raw); err == nil {
			t.Errorf("parseRules(%s) 应返回错误", raw)
		}
	}
}

func TestDecisionRulesTriggerBySignal(t *testing.T) {
	rules, err := parseRules(`{"must_have":["constraint:keyboard-navigation"],"if_mobile":["constraint:optimize-touch-targets","mode:dark"],"if_ux_focused":["style:minimalism"]}`)
	if err != nil {
		t.Fatal(err)
	}
	desktop := applyRules(rules, "accessible government portal")
	if !reflect.DeepEqual(desktop.constraints, []string{"keyboard-navigation"}) || desktop.mode != "" {
		t.Errorf("desktop = %+v", desktop)
	}
	if !reflect.DeepEqual(desktop.styleIDs, []string{"minimalism"}) {
		t.Errorf("accessible 应触发 if_ux_focused: %+v", desktop)
	}
	mobile := applyRules(rules, "accessible mobile government portal")
	if !reflect.DeepEqual(mobile.constraints, []string{"keyboard-navigation", "optimize-touch-targets"}) || mobile.mode != "dark" {
		t.Errorf("mobile = %+v", mobile)
	}
	if !reflect.DeepEqual(mobile.activated, []string{"must_have", "if_mobile", "if_ux_focused"}) {
		t.Errorf("activated = %v", mobile.activated)
	}
	// 词边界：luxury 里的 ux、iosk 里的 ios 都不触发。
	if got := applyRules(rules, "luxury kiosk"); len(got.activated) != 1 {
		t.Errorf("子串不应触发信号: %v", got.activated)
	}
}

func TestGenerateBookingSignalAddsConstraint(t *testing.T) {
	with := mustGenerate(t, "photography studio portfolio booking", "")
	without := mustGenerate(t, "photography studio portfolio", "")
	if !reflect.DeepEqual(with.Constraints, []string{"portfolio-showcase", "add-calendar-system"}) {
		t.Errorf("with booking: %v", with.Constraints)
	}
	if !reflect.DeepEqual(without.Constraints, []string{"portfolio-showcase"}) {
		t.Errorf("without booking: %v", without.Constraints)
	}
}

// 每个产品类型名作为 query 都应精确回到自己，且风格取推理给出的第一个可解析风格。
func TestEveryExactProductLabelResolvesToItself(t *testing.T) {
	d := mustData(t)
	for _, p := range readTable(t, "products.csv") {
		category := p["Product Type"]
		res := mustGenerate(t, category, "")
		if res.Category != category {
			t.Errorf("Generate(%q).Category = %q", category, res.Category)
			continue
		}
		rs, err := d.applyReasoning(category, category)
		if err != nil {
			t.Errorf("%s: %v", category, err)
			continue
		}
		var want string
		for _, pr := range rs.stylePriority {
			if s := d.resolveStyle(pr); s != nil {
				want = s["Style Category"]
				break
			}
		}
		if want == "" || res.Style != want {
			t.Errorf("%s: style = %q，期望 %q", category, res.Style, want)
		}
	}
}

func TestStyleAliasesHaveOneExactOwner(t *testing.T) {
	d := mustData(t)
	if got := d.resolveStyle("Minimalism")["Style ID"]; got != "minimalism-and-swiss-style" {
		t.Errorf("Minimalism -> %q", got)
	}
	if d.resolveStyle("Clean Science") != nil {
		t.Errorf("Clean Science 不应解析")
	}
	if got := d.resolveStyle("Holographic/HUD")["Style ID"]; got != "hud-sci-fi-fui" {
		t.Errorf("Holographic/HUD -> %q", got)
	}
}

func TestGenerateUnknownQueryReturnsError(t *testing.T) {
	_, err := Generate("xyzzy foo bar", "")
	if err == nil || !strings.Contains(err.Error(), "英文产品类型关键词") {
		t.Fatalf("err = %v", err)
	}
	if _, err := Generate("SaaS dashboard", "sepia"); err == nil {
		t.Fatalf("非法 mode 应返回错误")
	}
}

// ---- 与 Python 版 design_system.generate 的对照（期望值取自 search.py --design-system --json）----

func TestGenerateMatchesReferenceImplementation(t *testing.T) {
	cases := []struct {
		query, category, style, mode, primary, background, pairing string
		constraints                                                []string
	}{
		{"SaaS dashboard", "SaaS (General)", "Glassmorphism", "light", "#2563EB", "#F8FAFC", "Friendly SaaS", nil},
		{"photography studio portfolio booking", "Photography Studio", "Motion-Driven", "light", "#18181B", "#000000", "Minimalist Portfolio",
			[]string{"portfolio-showcase", "add-calendar-system"}},
		{"SaaS invoicing fintech B2B professional dark mode", "SaaS (General)", "Glassmorphism", "dark", "#2563EB", "#0F172A", "Friendly SaaS", nil},
		{"gaming esports leaderboard dark mode OLED", "Gaming", "3D & Hyperrealism", "dark", "#7C3AED", "#0F0F23", "Gaming Bold",
			[]string{"add-real-time-stats"}},
		{"patient portal mobile secure", "Patient Portal / Health Records", "Minimalism & Swiss Style", "light", "#0284C7", "#F0F9FF",
			"Bold Typography Mobile (Inter Poster)",
			[]string{"lab-results-timeline", "medication-list", "appointment-scheduling", "message-care-team", "family-access", "prioritize-clarity", "optimize-touch-targets"}},
		{"status page outage monitoring", "Status Page / Incident Management", "Dark Mode (OLED)", "dark", "#16A34A", "#0F172A",
			"Bold Typography Mobile (Inter Poster)",
			[]string{"service-status-matrix", "incident-timeline", "severity-badges", "maintenance-schedule", "uptime-history", "red-alert-colors"}},
	}
	for _, c := range cases {
		t.Run(c.query, func(t *testing.T) {
			r := mustGenerate(t, c.query, "")
			got := []string{r.Category, r.Style, r.Mode, r.Colors["--color-primary"], r.Colors["--color-background"], r.FontPairing}
			want := []string{c.category, c.style, c.mode, c.primary, c.background, c.pairing}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %q\nwant %q", got, want)
			}
			if len(r.Constraints) != len(c.constraints) || (len(c.constraints) > 0 && !reflect.DeepEqual(r.Constraints, c.constraints)) {
				t.Errorf("constraints = %v，期望 %v", r.Constraints, c.constraints)
			}
		})
	}
}

// ---- 明暗模式（test_design_system_mode.py）----

func TestRelativeLuminance(t *testing.T) {
	for hex, want := range map[string]float64{"#FFFFFF": 1, "#000000": 0, "#FFF": 1} {
		if got, ok := relativeLuminance(hex); !ok || got < want-1e-6 || got > want+1e-6 {
			t.Errorf("relativeLuminance(%q) = %v, %v", hex, got, ok)
		}
	}
	for _, bad := range []string{"", "nope", "#12", "#GGGGGG"} {
		if _, ok := relativeLuminance(bad); ok {
			t.Errorf("relativeLuminance(%q) 应无法解析", bad)
		}
	}
	if !paletteIsDark(row{"Background": "#1F2937"}) || paletteIsDark(row{"Background": "#E8ECF1"}) {
		t.Errorf("数据中最浅的暗色背景与最深的亮色背景判断错误")
	}
	if paletteIsDark(row{}) || paletteIsDark(nil) {
		t.Errorf("缺少 Background 不算暗色")
	}
}

func TestModeResolution(t *testing.T) {
	darkPrimary := row{"Light Mode ✓": "✓ Light mode only as exception", "Dark Mode ✓": "✓ Dark Mode Primary"}
	dual := row{"Light Mode ✓": "✓ Full", "Dark Mode ✓": "✓ Full"}
	if !styleIsDarkPrimary(darkPrimary) || styleIsDarkPrimary(dual) || styleIsDarkPrimary(row{}) {
		t.Errorf("styleIsDarkPrimary 判断错误")
	}
	if !styleIsDarkPrimary(row{"Preferred Mode": "dark"}) || styleIsDarkPrimary(row{"Preferred Mode": "light", "Dark Mode ✓": "✓ Dark Mode Primary"}) {
		t.Errorf("Preferred Mode 应优先")
	}
	for q, want := range map[string]bool{"fintech B2B professional dark mode": true, "gaming app OLED": true,
		"healthcare clinic booking app": false, "": false} {
		if got := queryWantsDark(q); got != want {
			t.Errorf("queryWantsDark(%q) = %v", q, got)
		}
	}
	if resolveColorMode("saas dark mode", dual) != "dark" || resolveColorMode("saas", darkPrimary) != "dark" || resolveColorMode("saas", dual) != "light" {
		t.Errorf("resolveColorMode 判断错误")
	}
}

func TestSelectPalette(t *testing.T) {
	light := row{"Product Type": "SaaS", "Background": "#F8FAFC", "Foreground": "#020617"}
	dark := row{"Product Type": "Fintech/Crypto", "Background": "#0F172A", "Foreground": "#F8FAFC"}
	if got := selectPalette([]row{light, dark}, "dark", "")["Background"]; got != "#0F172A" {
		t.Errorf("暗色模式应跳过浅色盘: %s", got)
	}
	if got := selectPalette([]row{light}, "dark", "")["Background"]; got != "#F8FAFC" {
		t.Errorf("没有暗色盘时退回第一个: %s", got)
	}
	if got := selectPalette([]row{dark, light}, "light", "")["Background"]; got != "#0F172A" {
		t.Errorf("亮色模式保持排名第一: %s", got)
	}
	if len(selectPalette(nil, "dark", "")) != 0 {
		t.Errorf("空结果应返回空配色")
	}
	derived := selectPalette([]row{light, dark}, "dark", "SaaS")
	if derived["Product Type"] != "SaaS" || !paletteIsDark(derived) {
		t.Errorf("同产品类型的浅色盘应派生暗色表面: %v", derived)
	}
	if contrastRatio(derived["Ring"], derived["Background"]) < 3 {
		t.Errorf("派生的 Ring 对比度不足: %v", derived["Ring"])
	}
}

func TestFilterAntiPatterns(t *testing.T) {
	both := "Excessive animation + Dark mode by default"
	if got := filterAntiPatterns(both, "dark"); !reflect.DeepEqual(got, []string{"Excessive animation"}) {
		t.Errorf("dark: %v", got)
	}
	if got := filterAntiPatterns(both, "light"); !reflect.DeepEqual(got, []string{"Excessive animation", "Dark mode by default"}) {
		t.Errorf("light: %v", got)
	}
	if got := filterAntiPatterns("Complex jargon + Tiny tap targets", "dark"); len(got) != 2 {
		t.Errorf("无关反模式应保留: %v", got)
	}
	if got := filterAntiPatterns("", "dark"); len(got) != 0 {
		t.Errorf("空输入: %v", got)
	}
}

func TestDarkQueryIsCoherent(t *testing.T) {
	r := mustGenerate(t, "SaaS invoicing fintech B2B professional dark mode", "")
	bg, fg := r.Colors["--color-background"], r.Colors["--color-foreground"]
	if !paletteIsDark(row{"Background": bg}) {
		t.Errorf("暗色查询得到亮色背景 %s", bg)
	}
	lb, _ := relativeLuminance(bg)
	lf, _ := relativeLuminance(fg)
	if lf <= lb {
		t.Errorf("前景 %s 应比背景 %s 亮", fg, bg)
	}
	for _, a := range r.AntiPatterns {
		if strings.Contains(strings.ToLower(a), "dark mode") {
			t.Errorf("暗色模式不应再建议避免暗色: %v", r.AntiPatterns)
		}
	}
	if light := mustGenerate(t, "healthcare clinic booking app", ""); light.Mode != "light" || paletteIsDark(row{"Background": light.Colors["--color-background"]}) {
		t.Errorf("亮色查询应得到亮色背景: %+v", light)
	}
}

func TestExplicitModeOverridesAuto(t *testing.T) {
	r := mustGenerate(t, "SaaS dashboard", "dark")
	if r.Mode != "dark" || !paletteIsDark(row{"Background": r.Colors["--color-background"]}) {
		t.Errorf("mode=dark: %s %s", r.Mode, r.Colors["--color-background"])
	}
	if auto := mustGenerate(t, "SaaS dashboard", "auto"); auto.Mode != "light" {
		t.Errorf("mode=auto: %s", auto.Mode)
	}
	if forced := mustGenerate(t, "SaaS invoicing dark mode", "light"); forced.Mode != "light" {
		t.Errorf("mode=light 应覆盖查询里的 dark mode: %s", forced.Mode)
	}
}

func TestSemanticColorPairsMeetContrast(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		c := mustGenerate(t, "SaaS dashboard", mode).Colors
		for _, pair := range [][2]string{
			{"on-primary", "primary"}, {"on-secondary", "secondary"}, {"on-accent", "accent"}, {"foreground", "background"},
			{"card-foreground", "card"}, {"muted-foreground", "muted"}, {"on-destructive", "destructive"},
		} {
			fg, bg := c["--color-"+pair[0]], c["--color-"+pair[1]]
			if fg == "" || bg == "" {
				t.Errorf("%s: 缺少 %s 或 %s", mode, pair[0], pair[1])
			} else if ratio := contrastRatio(fg, bg); ratio < 4.5 {
				t.Errorf("%s: %s(%s) 对 %s(%s) 对比度 %.2f < 4.5", mode, pair[0], fg, pair[1], bg, ratio)
			}
		}
	}
}

// ---- 输出 ----

func TestMarkdownOutput(t *testing.T) {
	md := mustGenerate(t, "SaaS dashboard", "").Markdown()
	for _, want := range []string{"SaaS (General)", "Glassmorphism", "Hero + Features + CTA", "```css\n:root {", "--color-primary: #2563EB;",
		"Plus Jakarta Sans, system-ui, -apple-system, sans-serif", "要避免：Excessive animation；Dark mode by default"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown 缺少 %q:\n%s", want, md)
		}
	}
	for _, bad := range []string{"fonts.googleapis", "@import"} {
		if strings.Contains(md, bad) {
			t.Errorf("Markdown 不应包含 %q", bad)
		}
	}
	if len(md) > 1800 {
		t.Errorf("Markdown 应保持精简，实际 %d 字节", len(md))
	}
}

func TestGenerateConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, err := Generate("SaaS dashboard", ""); err != nil || r.Category != "SaaS (General)" {
				t.Errorf("Generate = %+v, %v", r, err)
			}
		}()
	}
	wg.Wait()
}
