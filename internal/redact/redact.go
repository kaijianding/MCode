package redact

import (
	"regexp"
	"strings"
)

// 凭证脱敏规则，覆盖常见厂商 token 前缀。
// 这是一层尽力而为的保护，无法识别的形态仍会原样通过。
var rules = []struct {
	re   *regexp.Regexp
	repl string
}{
	// URL userinfo（https://user:pass@host）。
	{regexp.MustCompile(`(?i)(\bhttps?://)[^\s/@"'<>]+@`), "${1}"},
	{regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{8,}`), "Bearer ***"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}`), "sk-***"},
	{regexp.MustCompile(`\b(gh[pousr]_)[A-Za-z0-9]{20,}`), "${1}***"},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`), "github_pat_***"},
	{regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}`), "AIza***"},
	{regexp.MustCompile(`\b(xox[abp]-)[A-Za-z0-9-]{10,}`), "${1}***"},
	// PEM 私钥块（含 RSA/EC/OPENSSH/ENCRYPTED 等前缀，跨多行非贪婪）。
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`), "-----BEGIN PRIVATE KEY-----***-----END PRIVATE KEY-----"},
	{regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`), "${1}***"},
	{regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), "glpat-***"},
	{regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}`), "hf_***"},
	// 字段赋值（含 JSON 引号形式、query 参数）：只掩掉值。
	{regexp.MustCompile(`(?i)([A-Za-z0-9_-]*(?:token|password|passwd|secret|api[_-]?key|apikey|credentials?|private[_-]?key)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s,;"'&]+)`), "${1}***"},
}

func containsFoldSubstring(s, lowerNeedle string) bool {
	if len(s) < len(lowerNeedle) {
		return false
	}
	for i := 0; i <= len(s)-len(lowerNeedle); i++ {
		match := true
		for j := 0; j < len(lowerNeedle); j++ {
			b := s[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != lowerNeedle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func maybeHasAssignmentSecret(s string) bool {
	if !strings.ContainsAny(s, ":=") {
		return false
	}
	// 包含 Unicode 大小写折叠字符（\u212a Kelvin 'K'、\u017f long 's'）时保守放行给正则精确判断。
	if strings.ContainsRune(s, '\u212a') || strings.ContainsRune(s, '\u017f') {
		return true
	}
	return containsFoldSubstring(s, "token") ||
		containsFoldSubstring(s, "pass") ||
		containsFoldSubstring(s, "secret") ||
		containsFoldSubstring(s, "key") ||
		containsFoldSubstring(s, "credential")
}

// Secrets 掩码文本中可识别的凭证（Bearer、各类 API key、token 赋值等），其余文本保持不变。
func Secrets(s string) string {
	if s == "" {
		return s
	}
	if strings.IndexByte(s, '@') >= 0 && strings.Contains(s, "://") {
		s = rules[0].re.ReplaceAllString(s, rules[0].repl)
	}
	if containsFoldSubstring(s, "bearer") || strings.ContainsRune(s, '\u017f') {
		s = rules[1].re.ReplaceAllString(s, rules[1].repl)
	}
	if strings.Contains(s, "sk-") {
		s = rules[2].re.ReplaceAllString(s, rules[2].repl)
	}
	if strings.Contains(s, "gh") && strings.IndexByte(s, '_') >= 0 {
		s = rules[3].re.ReplaceAllString(s, rules[3].repl)
	}
	if strings.Contains(s, "github_pat_") {
		s = rules[4].re.ReplaceAllString(s, rules[4].repl)
	}
	if strings.Contains(s, "AIza") {
		s = rules[5].re.ReplaceAllString(s, rules[5].repl)
	}
	if strings.Contains(s, "xox") {
		s = rules[6].re.ReplaceAllString(s, rules[6].repl)
	}
	if strings.Contains(s, "PRIVATE KEY") {
		s = rules[7].re.ReplaceAllString(s, rules[7].repl)
	}
	if strings.Contains(s, "AKIA") || strings.Contains(s, "ASIA") {
		s = rules[8].re.ReplaceAllString(s, rules[8].repl)
	}
	if strings.Contains(s, "glpat-") {
		s = rules[9].re.ReplaceAllString(s, rules[9].repl)
	}
	if strings.Contains(s, "hf_") {
		s = rules[10].re.ReplaceAllString(s, rules[10].repl)
	}
	if maybeHasAssignmentSecret(s) {
		s = rules[11].re.ReplaceAllString(s, rules[11].repl)
	}
	return s
}
