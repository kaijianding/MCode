package redact

import (
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestRedactSecretsInvariantsProp 验证 F01 凭证脱敏不变量：
// 1. 随机生成的已知前缀密钥/Token/PEM 私钥/字段赋值嵌入任意文本后，脱敏输出不再包含原始明文密钥；
// 2. 幂等性：Secrets(Secrets(s)) == Secrets(s)；
// 3. 纯净无凭证文本原样返回。
func TestRedactSecretsInvariantsProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		kind := rapid.SampledFrom([]string{"bearer", "sk", "ghp", "ghpat", "aiza", "xoxb", "aws", "glpat", "hf", "pem", "kv", "urlinfo"}).Draw(rt, "kind")
		tokBody := rapid.StringMatching(`[A-Za-z0-9]{32,40}`).Draw(rt, "tokBody")
		awsBody := rapid.StringMatching(`[0-9A-Z]{16}`).Draw(rt, "awsBody")

		var rawSecret, needle string
		switch kind {
		case "bearer":
			rawSecret = "Bearer " + tokBody
			needle = tokBody
		case "sk":
			rawSecret = "sk-" + tokBody
			needle = tokBody
		case "ghp":
			rawSecret = "ghp_" + tokBody
			needle = tokBody
		case "ghpat":
			rawSecret = "github_pat_" + tokBody
			needle = tokBody
		case "aiza":
			rawSecret = "AIza" + tokBody[:30]
			needle = tokBody[:30]
		case "xoxb":
			rawSecret = "xoxb-" + tokBody[:14]
			needle = tokBody[:14]
		case "aws":
			rawSecret = "AKIA" + awsBody
			needle = awsBody
		case "glpat":
			rawSecret = "glpat-" + tokBody[:22]
			needle = tokBody[:22]
		case "hf":
			rawSecret = "hf_" + tokBody[:30]
			needle = tokBody[:30]
		case "pem":
			rawSecret = fmt.Sprintf("-----BEGIN RSA PRIVATE KEY-----\n%s\n-----END RSA PRIVATE KEY-----", tokBody)
			needle = tokBody
		case "kv":
			rawSecret = `api_key="` + tokBody + `"`
			needle = tokBody
		case "urlinfo":
			rawSecret = "https://alice:" + tokBody + "@example.com/repo"
			needle = tokBody
		}

		prefix := rapid.StringMatching(`[a-z0-9 \n:,]{0,12}`).Draw(rt, "prefix")
		suffix := rapid.StringMatching(`[a-z0-9 \n.,]{0,12}`).Draw(rt, "suffix")
		input := prefix + " " + rawSecret + " " + suffix

		once := Secrets(input)
		if strings.Contains(once, needle) {
			rt.Fatalf("Secrets failed to redact %s secret %q in output %q", kind, needle, once)
		}
		twice := Secrets(once)
		if twice != once {
			rt.Fatalf("Secrets is not idempotent:\nonce=%q\ntwice=%q", once, twice)
		}

		clean := rapid.StringMatching(`[a-z0-9 .,;\n/-]{0,60}`).Draw(rt, "clean")
		if got := Secrets(clean); got != clean {
			rt.Fatalf("clean text mutated by Secrets: in=%q out=%q", clean, got)
		}
	})
}

func secretsOracle(s string) string {
	for _, r := range rules {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}

// TestRedactFastGateOracleProp 验证加了快速字节预筛的 Secrets 与全量 12 条正则串联 100% 逐字节等价。
func TestRedactFastGateOracleProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		tokens := []string{
			"Bearer abcdefgh123",
			"bearer_wrong",
			"sk-12345678abcd",
			"ghp_1234567890abcdefghij",
			"github_pat_1234567890abcdefghij",
			"AIzaSyD-1234567890abcdefghij123456",
			"xoxb-1234567890ab",
			"AKIA1234567890ABCDEF",
			"glpat-1234567890abcdefghij",
			"hf_1234567890abcdefghij1234567890",
			"-----BEGIN RSA PRIVATE KEY-----\nabcd\n-----END RSA PRIVATE KEY-----",
			"https://u:p@example.com/a",
			"TOKEN=secretval",
			"password: \"my secret\"",
			"api_key=abc123",
			"api\u212aey=abc",
			"http\u017f://u:p@host",
			"normal log 12:34:56 count=5 path=/tmp/foo",
			"中文日志内容：",
		}
		nParts := rapid.IntRange(0, 6).Draw(rt, "nParts")
		var b strings.Builder
		for i := 0; i < nParts; i++ {
			if rapid.Bool().Draw(rt, fmt.Sprintf("useTok%d", i)) {
				b.WriteString(rapid.SampledFrom(tokens).Draw(rt, fmt.Sprintf("tok%d", i)))
			} else {
				b.WriteString(rapid.StringN(0, 20, -1).Draw(rt, fmt.Sprintf("rand%d", i)))
			}
		}
		input := b.String()
		got := Secrets(input)
		want := secretsOracle(input)
		if got != want {
			rt.Fatalf("fast-gated Secrets(%q) =\n  %q\nwant:\n  %q", input, got, want)
		}
	})
}
