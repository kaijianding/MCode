package git

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// referenceParseUnifiedDiff 是按原 splitLines 语义编写的参考解析实现，用于与原地扫描优化版逐项比对。
func referenceParseUnifiedDiff(data []byte, deferLarge bool) ([]FileDiff, error) {
	if len(data) == 0 {
		return []FileDiff{}, nil
	}
	lines := splitLines(data)
	var diffs []FileDiff
	var current *FileDiff
	var currentHunk *Hunk
	var oldNo, newNo int
	var fallbackOld, fallbackNew string
	var fileLines []string
	var fileLineCount, fileByteCount int
	var fileAdditions, fileDeletions int
	var inHunk bool

	flushHunk := func() {
		if currentHunk != nil && current != nil {
			current.Hunks = append(current.Hunks, *currentHunk)
			currentHunk = nil
		}
	}
	flushFile := func() {
		if current == nil {
			return
		}
		flushHunk()
		if current.Status == "" {
			current.Status = "modified"
		}
		switch current.Status {
		case "added":
			current.OldPath = ""
			if current.NewPath == "" {
				current.NewPath = fallbackNew
			}
		case "deleted":
			current.NewPath = ""
			if current.OldPath == "" {
				current.OldPath = fallbackOld
			}
		case "renamed":
			if current.OldPath == "" {
				current.OldPath = fallbackOld
			}
			if current.NewPath == "" {
				current.NewPath = fallbackNew
			}
		default:
			if current.OldPath == "" {
				current.OldPath = fallbackOld
			}
			if current.NewPath == "" {
				current.NewPath = fallbackNew
			}
			if current.OldPath == "" && current.NewPath != "" {
				current.OldPath = current.NewPath
			} else if current.NewPath == "" && current.OldPath != "" {
				current.NewPath = current.OldPath
			}
		}
		current.Additions = fileAdditions
		current.Deletions = fileDeletions
		if current.IsDeferred {
			current.Hunks = []Hunk{}
			current.DeferredPatch = strings.Join(fileLines, "\n")
		}
		diffs = append(diffs, *current)
		current = nil
		fallbackOld, fallbackNew = "", ""
		fileLines = nil
		fileLineCount, fileByteCount, fileAdditions, fileDeletions = 0, 0, 0, 0
		inHunk = false
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			fOld, fNew := parseDiffGitPaths(line)
			fallbackOld, fallbackNew = fOld, fNew
			current = &FileDiff{OldPath: fOld, NewPath: fNew, Status: "modified", Hunks: []Hunk{}}
			fileLines = append(fileLines, line)
			fileLineCount = 1
			fileByteCount = len(line) + 1
			continue
		}
		if current == nil {
			continue
		}
		fileLines = append(fileLines, line)
		fileLineCount++
		fileByteCount += len(line) + 1
		isHunkHeader := strings.HasPrefix(line, "@@")
		if isHunkHeader {
			inHunk = true
		} else if inHunk && len(line) > 0 {
			switch line[0] {
			case '+':
				fileAdditions++
			case '-':
				fileDeletions++
			}
		}
		if deferLarge && !current.IsDeferred && (fileLineCount > deferredPatchLineThreshold || fileByteCount > deferredPatchByteThreshold) {
			current.IsDeferred = true
			currentHunk = nil
			current.Hunks = []Hunk{}
		}
		if currentHunk == nil && !isHunkHeader {
			if strings.HasPrefix(line, "new file mode") {
				current.Status = "added"
			} else if strings.HasPrefix(line, "deleted file mode") {
				current.Status = "deleted"
			} else if strings.HasPrefix(line, "rename from ") {
				current.Status = "renamed"
				current.OldPath = cleanDiffPath(line[len("rename from "):])
			} else if strings.HasPrefix(line, "rename to ") {
				current.Status = "renamed"
				current.NewPath = cleanDiffPath(line[len("rename to "):])
			} else if strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch") {
				current.Binary = true
			} else if strings.HasPrefix(line, "--- ") {
				pathPart := strings.TrimSpace(line[4:])
				if pathPart == "/dev/null" {
					current.Status = "added"
				} else {
					current.OldPath = cleanDiffPath(pathPart)
				}
			} else if strings.HasPrefix(line, "+++ ") {
				pathPart := strings.TrimSpace(line[4:])
				if pathPart == "/dev/null" {
					current.Status = "deleted"
				} else {
					current.NewPath = cleanDiffPath(pathPart)
				}
			}
			continue
		}
		if isHunkHeader {
			if current.IsDeferred {
				currentHunk = nil
				continue
			}
			flushHunk()
			oldStart, oldLines, newStart, newLines, err := parseHunkHeader(line)
			if err != nil {
				continue
			}
			oldNo, newNo = oldStart, newStart
			currentHunk = &Hunk{OldStart: oldStart, OldLines: oldLines, NewStart: newStart, NewLines: newLines, Header: line, Lines: []Line{}}
			continue
		}
		if currentHunk != nil && len(line) > 0 {
			switch line[0] {
			case '+':
				currentHunk.Lines = append(currentHunk.Lines, Line{Kind: '+', Text: line[1:], NewNo: newNo})
				newNo++
			case '-':
				currentHunk.Lines = append(currentHunk.Lines, Line{Kind: '-', Text: line[1:], OldNo: oldNo})
				oldNo++
			case ' ':
				currentHunk.Lines = append(currentHunk.Lines, Line{Kind: ' ', Text: line[1:], OldNo: oldNo, NewNo: newNo})
				oldNo++
				newNo++
			}
		}
	}
	flushFile()
	return diffs, nil
}

// TestParseUnifiedDiffOracleProp 验证原地单遍扫描解析与参考实现对随机多文件 diff（含 CRLF、rename、binary、deferLarge）完全等价。
func TestParseUnifiedDiffOracleProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		nFiles := rapid.IntRange(0, 5).Draw(rt, "nFiles")
		var b strings.Builder
		eol := "\n"
		if rapid.Bool().Draw(rt, "crlf") {
			eol = "\r\n"
		}
		for f := 0; f < nFiles; f++ {
			name := fmt.Sprintf("pkg/file_%d.go", f)
			kind := rapid.SampledFrom([]string{"mod", "add", "del", "ren", "bin", "large"}).Draw(rt, "kind")
			switch kind {
			case "add":
				b.WriteString(fmt.Sprintf("diff --git a/%s b/%s%snew file mode 100644%s--- /dev/null%s+++ b/%s%s", name, name, eol, eol, eol, name, eol))
			case "del":
				b.WriteString(fmt.Sprintf("diff --git a/%s b/%s%sdeleted file mode 100644%s--- a/%s%s+++ /dev/null%s", name, name, eol, eol, name, eol, eol))
			case "ren":
				b.WriteString(fmt.Sprintf("diff --git a/old_%d.go b/%s%srename from old_%d.go%srename to %s%s", f, name, eol, f, eol, name, eol))
			case "bin":
				b.WriteString(fmt.Sprintf("diff --git a/%s b/%s%sBinary files a/%s and b/%s differ%s", name, name, eol, name, name, eol))
				continue
			default:
				b.WriteString(fmt.Sprintf("diff --git a/%s b/%s%s--- a/%s%s+++ b/%s%s", name, name, eol, name, eol, name, eol))
			}
			lineCount := rapid.IntRange(1, 20).Draw(rt, "lines")
			if kind == "large" {
				lineCount = deferredPatchLineThreshold + 10
			}
			b.WriteString(fmt.Sprintf("@@ -1,%d +1,%d @@%s", lineCount, lineCount, eol))
			for l := 0; l < lineCount; l++ {
				op := rapid.SampledFrom([]string{" ", "+", "-", "\\ No newline at end of file"}).Draw(rt, "op")
				if strings.HasPrefix(op, "\\") {
					b.WriteString(op + eol)
				} else {
					b.WriteString(fmt.Sprintf("%sline %d%s", op, l, eol))
				}
			}
		}
		raw := []byte(b.String())
		if len(raw) > 0 && rapid.Bool().Draw(rt, "trimTrailingNL") {
			raw = []byte(strings.TrimSuffix(string(raw), eol))
		}
		deferLarge := rapid.Bool().Draw(rt, "deferLarge")
		got, err1 := parseUnifiedDiff(raw, deferLarge)
		want, err2 := referenceParseUnifiedDiff(raw, deferLarge)
		if (err1 != nil) != (err2 != nil) || !reflect.DeepEqual(got, want) {
			rt.Fatalf("parseUnifiedDiff mismatch (defer=%v):\ngot=%+v (err=%v)\nwant=%+v (err=%v)", deferLarge, got, err1, want, err2)
		}
	})
}

// FuzzParseUnifiedDiff 对任意字节输入验证 ParseUnifiedDiff 永不 panic 且能安全处理任意截断/异常行。
func FuzzParseUnifiedDiff(f *testing.F) {
	f.Add([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new\n"))
	f.Add([]byte("diff --git \"a/with space.txt\" \"b/with space.txt\"\r\nBinary files differ\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseUnifiedDiff(data)
	})
}
