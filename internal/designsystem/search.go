package designsystem

import (
	"encoding/csv"
	"fmt"
	"io/fs"
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"mcode/internal/builtinskills"
)

type row map[string]string

// get 对应 Python 的 dict.get(key, def)：键存在时返回其值（可为空串），不存在才用默认值。
func (r row) get(key, def string) string {
	if v, ok := r[key]; ok {
		return v
	}
	return def
}

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("to in on at is of by or an if no so do be we it as the and for are was") {
		stopwords[w] = true
	}
}

// synonyms 按变体长度降序替换（与 core.py 的 _SYNONYMS 一致）。
var synonyms = [][2]string{
	{"customisation", "customization"}, {"organisation", "organization"}, {"light-mode", "light"},
	{"e-commerce", "ecommerce"}, {"dark-mode", "dark"}, {"behaviour", "behavior"},
	{"lightmode", "light"}, {"darkmode", "dark"}, {"sign-up", "signup"}, {"log-in", "login"},
	{"colours", "colors"}, {"colour", "color"}, {"q&a", "question answer"}, {"ux/ui", "ux ui"},
	{"a11y", "accessibility"}, {"nav", "navigation"},
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// phraseIndex 返回 phrase 在 text 中首个两侧非单词字符的位置（对应 (?<!\w)phrase(?!\w)），没有则 -1。
func phraseIndex(text, phrase string, from int) int {
	for from <= len(text) {
		i := strings.Index(text[from:], phrase)
		if i < 0 {
			return -1
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(phrase):])
		if (i == 0 || !isWordRune(before)) && (i+len(phrase) == len(text) || !isWordRune(after)) {
			return i
		}
		from = i + 1
	}
	return -1
}

func containsPhrase(text, phrase string) bool { return phraseIndex(text, phrase, 0) >= 0 }

func normalize(text string) string {
	for _, s := range synonyms {
		var b strings.Builder
		for {
			i := phraseIndex(text, s[0], 0)
			if i < 0 {
				break
			}
			b.WriteString(text[:i] + s[1])
			text = text[i+len(s[0]):]
		}
		text = b.String() + text
	}
	return text
}

// tokenize：小写、同义词归一、标点转空格、保留长度 >= 2 且非停用词的词。
func tokenize(text string) []string {
	text = normalize(strings.ToLower(text))
	text = strings.Map(func(r rune) rune {
		if isWordRune(r) || unicode.IsSpace(r) {
			return r
		}
		return ' '
	}, text)
	var out []string
	for _, w := range strings.Fields(text) {
		if utf8.RuneCountInString(w) >= 2 && !stopwords[w] {
			out = append(out, w)
		}
	}
	return out
}

// bm25 是对若干行文本字段的 BM25 索引（k1=1.5, b=0.75）。
type bm25 struct {
	rows   []row
	tf     []map[string]int
	docLen []int
	avgdl  float64
	idf    map[string]float64
}

func newBM25(rows []row, cols []string) *bm25 {
	ix := &bm25{rows: rows, idf: map[string]float64{}}
	if len(rows) == 0 {
		return ix
	}
	df := map[string]int{}
	total := 0
	for _, r := range rows {
		parts := make([]string, len(cols))
		for i, c := range cols {
			parts[i] = r[c]
		}
		tokens := tokenize(strings.Join(parts, " "))
		tf := map[string]int{}
		for _, t := range tokens {
			tf[t]++
		}
		for t := range tf {
			df[t]++
		}
		ix.tf = append(ix.tf, tf)
		ix.docLen = append(ix.docLen, len(tokens))
		total += len(tokens)
	}
	ix.avgdl = float64(total) / float64(len(rows))
	if ix.avgdl == 0 {
		ix.avgdl = 1
	}
	n := float64(len(rows))
	for t, f := range df {
		ix.idf[t] = math.Log((n-float64(f)+0.5)/(float64(f)+0.5) + 1)
	}
	return ix
}

// search 返回得分 > 0 的前 max 行；最高分不超过 minScore 时放弃（对应 core.py 的 abstain）。
func (ix *bm25) search(query string, minScore float64, max int) []row {
	if len(ix.rows) == 0 {
		return nil
	}
	const k1, b = 1.5, 0.75
	tokens := tokenize(query)
	scores := make([]float64, len(ix.rows))
	order := make([]int, len(ix.rows))
	for i := range ix.rows {
		order[i] = i
		for _, t := range tokens {
			idf, ok := ix.idf[t]
			if !ok {
				continue
			}
			tf := float64(ix.tf[i][t])
			scores[i] += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*float64(ix.docLen[i])/ix.avgdl))
		}
	}
	sort.SliceStable(order, func(a, c int) bool { return scores[order[a]] > scores[order[c]] })
	if scores[order[0]] <= minScore {
		return nil
	}
	var out []row
	for _, i := range order {
		if len(out) == max || scores[i] <= 0 {
			break
		}
		out = append(out, ix.rows[i])
	}
	return out
}

// data 是解析一次后只读共享的数据集与索引。
type data struct {
	products, colors, typography, activeStyles *bm25
	styles                                     []row
	styleLookup                                map[string]row
	reasoning                                  map[string]row // 键为小写 UI_Category
}

var (
	loadOnce sync.Once
	loaded   *data
	loadErr  error
)

func loadData() (*data, error) {
	loadOnce.Do(func() { loaded, loadErr = parseData() })
	return loaded, loadErr
}

func readCSV(fsys fs.FS, name string) ([]row, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("%s: 空文件", name)
	}
	head := records[0]
	rows := make([]row, 0, len(records)-1)
	for _, rec := range records[1:] {
		m := row{}
		for i, h := range head {
			if i < len(rec) {
				m[h] = rec[i]
			}
		}
		rows = append(rows, m)
	}
	return rows, nil
}

func parseData() (*data, error) {
	fsys, err := builtinskills.DesignData()
	if err != nil {
		return nil, err
	}
	var tables [5][]row
	for i, name := range []string{"products.csv", "colors.csv", "typography.csv", "styles.csv", "ui-reasoning.csv"} {
		if tables[i], err = readCSV(fsys, name); err != nil {
			return nil, err
		}
	}
	d := &data{styles: tables[3], styleLookup: map[string]row{}, reasoning: map[string]row{}}
	d.products = newBM25(tables[0], []string{"Product Type", "Keywords", "Primary Style Recommendation", "Key Considerations"})
	d.colors = newBM25(tables[1], []string{"Product Type", "Notes"})
	d.typography = newBM25(tables[2], []string{"Font Pairing Name", "Category", "Mood/Style Keywords", "Best For", "Heading Font", "Body Font"})
	var active []row
	for _, s := range d.styles {
		if s.get("Status", "active") == "active" {
			active = append(active, s)
		}
		for _, id := range styleIdentities(s) {
			d.styleLookup[strings.ToLower(id)] = s
		}
	}
	d.activeStyles = newBM25(active, []string{"Style ID", "Style Category", "Aliases", "Keywords", "Best For", "Type", "AI Prompt Keywords"})
	for _, r := range tables[4] {
		key := strings.ToLower(strings.TrimSpace(r["UI_Category"]))
		if _, ok := d.reasoning[key]; !ok {
			d.reasoning[key] = r
		}
	}
	return d, nil
}

// styleIdentities 返回风格的 ID、分类名与别名（去空白、去空值）。
func styleIdentities(s row) []string {
	var out []string
	for _, v := range append([]string{s["Style ID"], s["Style Category"]}, strings.Split(s["Aliases"], "|")...) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// resolveStyle 按 ID、分类名或别名取风格，已弃用的沿 Parent Style ID 找到有效风格；找不到返回 nil。
func (d *data) resolveStyle(ref string) row {
	s := d.styleLookup[strings.ToLower(strings.TrimSpace(ref))]
	seen := map[string]bool{}
	for s != nil && s.get("Status", "active") == "deprecated" {
		id, parent := s["Style ID"], s["Parent Style ID"]
		if parent == "" || seen[id] {
			return nil
		}
		seen[id] = true
		s = d.styleLookup[strings.ToLower(parent)]
	}
	return s
}

var genericTokens = map[string]bool{"app": true, "design": true, "interface": true, "style": true, "system": true, "ui": true}

func wordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.FieldsFunc(normalize(strings.ToLower(text)), func(r rune) bool { return !isWordRune(r) }) {
		set[w] = true
	}
	return set
}

// styleIdentity 对应 core._style_identity：查询与某风格标识完全相同，或标识的全部词都在查询里时，直接取该风格。
func (d *data) styleIdentity(query string) row {
	folded := strings.ToLower(strings.TrimSpace(query))
	queryTokens := wordSet(folded)
	type cand struct {
		distinctive, size, length int
		row                       row
	}
	var cands []cand
	for _, s := range d.styles {
		for _, id := range styleIdentities(s) {
			if strings.ToLower(id) == folded {
				return s
			}
		}
		for _, id := range styleIdentities(s) {
			tokens := wordSet(id)
			subset, long, distinctive := len(tokens) > 0, false, 0
			for t := range tokens {
				subset = subset && queryTokens[t]
				long = long || utf8.RuneCountInString(t) >= 4
				if !genericTokens[t] {
					distinctive++
				}
			}
			if subset && long {
				cands = append(cands, cand{distinctive, len(tokens), utf8.RuneCountInString(id), s})
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].distinctive != cands[j].distinctive {
			return cands[i].distinctive > cands[j].distinctive
		}
		return cands[i].size > cands[j].size
	})
	best, owners := cands[0], map[string]row{}
	for _, c := range cands {
		if c.distinctive == best.distinctive && c.size == best.size && c.length == best.length {
			owners[c.row["Style ID"]] = c.row
		}
	}
	if len(owners) == 1 {
		return best.row
	}
	return nil
}

// searchStyles 对应 core.search(query, "style", 3)：先按标识精确取行（已弃用的跳到替代风格），否则 BM25。
func (d *data) searchStyles(query string) []row {
	if m := d.styleIdentity(query); m != nil {
		if m.get("Status", "active") != "deprecated" {
			return []row{m}
		}
		target := m["Parent Style ID"]
		if target == "" && m["Replacement Domain"] == "style" {
			target = m["Replacement ID"]
		}
		if target == "" && m["Replacement Domain"] != "" && m["Replacement ID"] != "" {
			return nil // 替代项在别的域，不再检索
		}
		if target != "" {
			for _, s := range d.styles {
				if s["Style ID"] == target {
					return []row{s}
				}
			}
		}
	}
	return d.activeStyles.search(query, 4.3, 3)
}
