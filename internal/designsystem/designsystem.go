// Package designsystem 按产品类型关键词生成精简设计规范（风格、配色、字体、约束、要避免的做法）。
// 逻辑移植自 ui-ux-pro-max 的 design_system.py / core.py，数据取自 builtinskills.DesignData()。
package designsystem

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Result 是一次生成的结构化结果。Colors 的键为 CSS 变量名（如 --color-primary）。
type Result struct {
	Category     string
	Mode         string // light 或 dark
	Style        string
	Pattern      string
	FontPairing  string
	Heading      string
	Body         string
	Colors       map[string]string
	Constraints  []string
	AntiPatterns []string
}

// colorVars 为 colors.csv 列到 CSS 变量的映射，顺序即输出顺序；def 为列缺失时的默认值。
var colorVars = []struct{ col, css, def string }{
	{"Primary", "--color-primary", "#2563EB"}, {"On Primary", "--color-on-primary", ""},
	{"Secondary", "--color-secondary", "#3B82F6"}, {"On Secondary", "--color-on-secondary", ""},
	{"Accent", "--color-accent", "#F97316"}, {"On Accent", "--color-on-accent", ""},
	{"Background", "--color-background", "#F8FAFC"}, {"Foreground", "--color-foreground", "#1E293B"},
	{"Card", "--color-card", ""}, {"Card Foreground", "--color-card-foreground", ""},
	{"Muted", "--color-muted", ""}, {"Muted Foreground", "--color-muted-foreground", ""},
	{"Border", "--color-border", ""}, {"Destructive", "--color-destructive", ""},
	{"On Destructive", "--color-on-destructive", ""}, {"Ring", "--color-ring", ""},
}

// reasoning 是某产品类型的推理结果（ui-reasoning.csv 行加上触发的 Decision_Rules）。
type reasoning struct {
	pattern, colorMood, typographyMood, antiPatterns, mode string
	stylePriority, constraints                             []string
}

func (d *data) applyReasoning(category, query string) (reasoning, error) {
	rule, ok := d.reasoning[strings.ToLower(strings.TrimSpace(category))]
	if !ok {
		return reasoning{pattern: "Hero + Features + CTA", colorMood: "Professional", typographyMood: "Clean",
			stylePriority: []string{"Minimalism", "Flat Design"}}, nil
	}
	rules, err := parseRules(rule["Decision_Rules"])
	if err != nil {
		return reasoning{}, fmt.Errorf("%s: %w", category, err)
	}
	a := applyRules(rules, query)
	r := reasoning{pattern: a.pattern, colorMood: rule["Color_Mood"], typographyMood: rule["Typography_Mood"],
		antiPatterns: rule["Anti_Patterns"], mode: a.mode, constraints: a.constraints}
	if r.pattern == "" {
		r.pattern = rule["Recommended_Pattern"]
	}
	for _, id := range a.styleIDs {
		name := id
		if s := d.resolveStyle(id); s != nil {
			name = s.get("Style Category", id)
		}
		r.stylePriority = append(r.stylePriority, name)
	}
	for _, s := range strings.Split(rule["Style_Priority"], "+") {
		r.stylePriority = append(r.stylePriority, strings.TrimSpace(s))
	}
	return r, nil
}

// Generate 按英文需求关键词生成设计规范。mode 为 auto（空串同 auto）、light 或 dark；
// auto 时依次取推理规则指定的模式、query 中的暗色关键词、风格自身偏好。
func Generate(query, mode string) (Result, error) {
	query = strings.TrimSpace(query)
	if mode == "auto" {
		mode = ""
	}
	if mode != "" && mode != "light" && mode != "dark" {
		return Result{}, fmt.Errorf("mode 只能是 auto、light 或 dark，收到 %q", mode)
	}
	d, err := loadData()
	if err != nil {
		return Result{}, fmt.Errorf("读取设计数据失败: %w", err)
	}
	products := d.products.search(query, 6.0, 1)
	if len(products) == 0 {
		return Result{}, errors.New("没有匹配到产品类型，请换用英文产品类型关键词（如 SaaS dashboard、fintech banking app、beauty spa booking）")
	}
	category := products[0]["Product Type"]
	rs, err := d.applyReasoning(category, query)
	if err != nil {
		return Result{}, err
	}

	var constraints []string
	for _, c := range rs.constraints {
		constraints = append(constraints, strings.ReplaceAll(c, "-", " "))
	}
	var parts []string
	for _, p := range append([]string{query, category}, strings.Join(constraints, " ")) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	resolved := strings.Join(parts, " ")
	styleQuery := resolved
	if len(rs.stylePriority) > 0 {
		styleQuery += " " + strings.Join(rs.stylePriority[:min(2, len(rs.stylePriority))], " ")
	}

	best := d.bestStyle(d.searchStyles(styleQuery), rs.stylePriority)
	colorMode := mode
	if colorMode == "" {
		colorMode = rs.mode
	}
	if colorMode == "" {
		colorMode = resolveColorMode(query, best)
	}
	palette := selectPalette(d.colors.search(rs.colorMood+" "+resolved, 0, 5), colorMode, category)
	font := row{}
	if fonts := d.typography.search(rs.typographyMood+" "+resolved, 0, 2); len(fonts) > 0 {
		font = fonts[0]
	}

	res := Result{
		Category: category, Mode: colorMode, Pattern: rs.pattern,
		Style:       best.get("Style Category", "Minimalism"),
		FontPairing: font["Font Pairing Name"],
		Heading:     font.get("Heading Font", "Inter"), Body: font.get("Body Font", "Inter"),
		Colors:       map[string]string{},
		Constraints:  rs.constraints,
		AntiPatterns: filterAntiPatterns(rs.antiPatterns, colorMode),
	}
	for _, c := range colorVars {
		res.Colors[c.css] = palette.get(c.col, c.def)
	}
	return res, nil
}

// bestStyle 对应 _select_best_match：推理给出的风格优先于 BM25 候选；没有候选时返回空行。
func (d *data) bestStyle(candidates []row, priority []string) row {
	if len(candidates) == 0 {
		return row{}
	}
	for _, p := range priority {
		if s := d.resolveStyle(p); s != nil {
			return s
		}
	}
	return candidates[0]
}

// ---- 明暗模式与配色 ----

var (
	darkPrimaryMarkers = []string{"dark mode primary", "dark primary", "dark-only", "dark only",
		"dark preferred", "dark focused", "dark-first", "dark rich", "light mode only as exception"}
	darkQueryMarkers       = []string{"dark mode", "dark theme", "dark ui", "dark-mode", "darkmode", "night mode", "midnight", "oled"}
	darkAntiPatternMarkers = []string{"dark mode", "dark modes", "dark theme"}
)

const darkBackgroundMaxLuminance = 0.18

// relativeLuminance 返回 #RGB / #RRGGBB 的 WCAG 相对亮度；无法解析时 ok 为 false。
func relativeLuminance(hex string) (lum float64, ok bool) {
	v := strings.TrimLeft(strings.TrimSpace(hex), "#")
	if len(v) == 3 {
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	}
	if len(v) != 6 {
		return 0, false
	}
	var lin [3]float64
	for i := range lin {
		n, err := strconv.ParseUint(v[i*2:i*2+2], 16, 8)
		if err != nil {
			return 0, false
		}
		c := float64(n) / 255
		if c <= 0.04045 {
			lin[i] = c / 12.92
		} else {
			lin[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*lin[0] + 0.7152*lin[1] + 0.0722*lin[2], true
}

func paletteIsDark(p row) bool {
	l, ok := relativeLuminance(p["Background"])
	return ok && l < darkBackgroundMaxLuminance
}

// contrastRatio 返回两个颜色的 WCAG 对比度；任一颜色无效时为 0。
func contrastRatio(a, b string) float64 {
	la, okA := relativeLuminance(a)
	lb, okB := relativeLuminance(b)
	if !okA || !okB {
		return 0
	}
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

func containsAny(text string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

func styleIsDarkPrimary(s row) bool {
	if pm := strings.ToLower(strings.TrimSpace(s["Preferred Mode"])); pm == "dark" || pm == "light" {
		return pm == "dark"
	}
	if s["Light Mode ✓"] == "not-recommended" && s["Dark Mode ✓"] == "supported" {
		return true
	}
	return containsAny(strings.ToLower(s["Light Mode ✓"]+" "+s["Dark Mode ✓"]), darkPrimaryMarkers)
}

func queryWantsDark(query string) bool { return containsAny(strings.ToLower(query), darkQueryMarkers) }

func resolveColorMode(query string, style row) string {
	if queryWantsDark(query) || styleIsDarkPrimary(style) {
		return "dark"
	}
	return "light"
}

// deriveDarkPalette 保留产品品牌色，换成可访问的暗色表面。
func deriveDarkPalette(p row) row {
	const bg = "#0F172A"
	ring := "#60A5FA"
	for _, c := range []string{p["Ring"], p["Accent"], p["Primary"]} {
		if contrastRatio(c, bg) >= 3 {
			ring = c
			break
		}
	}
	out := row{}
	for k, v := range p {
		out[k] = v
	}
	for k, v := range map[string]string{"Background": bg, "Foreground": "#F8FAFC", "Card": "#111827", "Card Foreground": "#F8FAFC",
		"Muted": "#1E293B", "Muted Foreground": "#CBD5E1", "Border": "#334155", "Ring": ring} {
		out[k] = v
	}
	return out
}

// selectPalette 对应 _select_palette_for_mode：同产品类型的配色优先（暗色模式下遇浅色盘则派生暗色表面），
// 其次暗色模式取第一个暗色盘，最后取排名第一的配色。
func selectPalette(palettes []row, mode, category string) row {
	if len(palettes) == 0 {
		return row{}
	}
	for _, p := range palettes {
		if p["Product Type"] == category {
			if mode == "dark" && !paletteIsDark(p) {
				return deriveDarkPalette(p)
			}
			return p
		}
	}
	if mode == "dark" {
		for _, p := range palettes {
			if paletteIsDark(p) {
				return p
			}
		}
	}
	return palettes[0]
}

// filterAntiPatterns 把 " + " 分隔的反模式拆成列表；暗色模式下去掉「不要用暗色」的条目。
func filterAntiPatterns(s, mode string) []string {
	var out []string
	for _, clause := range strings.Split(s, "+") {
		clause = strings.TrimSpace(clause)
		if clause != "" && !(mode == "dark" && containsAny(strings.ToLower(clause), darkAntiPatternMarkers)) {
			out = append(out, clause)
		}
	}
	return out
}

// ---- 输出 ----

const fontFallback = ", system-ui, -apple-system, sans-serif"

// Markdown 返回精简的 Markdown 设计规范。
func (r Result) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 设计规范：%s（%s模式）\n\n", r.Category, map[string]string{"dark": "暗色", "light": "亮色"}[r.Mode])
	fmt.Fprintf(&b, "- 风格：%s\n- 布局模式：%s\n", r.Style, r.Pattern)
	fmt.Fprintf(&b, "- 字体：标题 %s%s；正文 %s%s\n\n", r.Heading, fontFallback, r.Body, fontFallback)
	b.WriteString("```css\n:root {\n")
	for _, c := range colorVars {
		if v := r.Colors[c.css]; v != "" {
			fmt.Fprintf(&b, "  %s: %s;\n", c.css, v)
		}
	}
	b.WriteString("}\n```\n")
	if len(r.Constraints) > 0 {
		fmt.Fprintf(&b, "\n约束：%s\n", strings.Join(r.Constraints, "、"))
	}
	if len(r.AntiPatterns) > 0 {
		fmt.Fprintf(&b, "\n要避免：%s\n", strings.Join(r.AntiPatterns, "；"))
	}
	return b.String()
}
