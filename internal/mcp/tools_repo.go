package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"mcode/internal/repocache"
)

const (
	repoGitMaxArgs  = 64
	repoGitMaxBytes = 32 * 1024
)

func (r *Registry) registerRepoTools(s *Server) {
	r.Register(ToolDefinition{
		Name:        "repo_git",
		Description: "Run a read-only git command (log, show, diff, grep, ls-tree, rev-parse, rev-list, cat-file, blame, shortlog, for-each-ref, show-ref) on a shared local bare mirror of an external repository such as github.com/owner/repo. Use HEAD or <branch> (not origin/<branch>); list tags with for-each-ref or show-ref; pass start_line/end_line to read long output in chunks. Use this instead of git clone or GitHub API calls.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"repo": map[string]any{
					"type":        "string",
					"description": "External repository identifier such as github.com/owner/repo.",
				},
				"args": map[string]any{
					"type":        "array",
					"description": "Read-only git command and arguments.",
					"minItems":    1,
					"maxItems":    repoGitMaxArgs,
					"items": map[string]any{
						"type": "string",
					},
				},
				"fetch": map[string]any{
					"type":        "boolean",
					"description": "Optional. Force fetching from origin before running the command.",
				},
				"start_line": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"description": "Optional. 1-based inclusive start line of command output to return.",
				},
				"end_line": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"description": "Optional. 1-based inclusive end line of command output to return.",
				},
			},
			"required": []string{"repo", "args"},
		},
		IsWrite: false,
		Handler: handleRepoGit,
	})
}

func handleRepoGit(tc ToolContext, args map[string]any) ToolResult {
	if tc.Server == nil || tc.Server.opts.RepoCache == nil {
		return toolError(CodeInternal, "Repo cache is not configured.", false)
	}

	rawRepo, ok := args["repo"].(string)
	if !ok || strings.TrimSpace(rawRepo) == "" {
		return toolError(CodeInvalidArguments, "Argument 'repo' must be a non-empty string.", false)
	}

	rawArgs, ok := args["args"].([]any)
	if !ok || len(rawArgs) < 1 || len(rawArgs) > repoGitMaxArgs {
		return toolError(CodeInvalidArguments, fmt.Sprintf("Argument 'args' must contain 1 to %d items.", repoGitMaxArgs), false)
	}
	gitArgs := make([]string, len(rawArgs))
	for i, item := range rawArgs {
		s, ok := item.(string)
		if !ok {
			return toolError(CodeInvalidArguments, fmt.Sprintf("args[%d] must be a string.", i), false)
		}
		gitArgs[i] = s
	}

	var forceFetch bool
	if rawFetch, exists := args["fetch"]; exists {
		b, ok := rawFetch.(bool)
		if !ok {
			return toolError(CodeInvalidArguments, "Argument 'fetch' must be a boolean.", false)
		}
		forceFetch = b
	}

	startLine, err := parseOptionalPositiveInt(args, "start_line")
	if err != nil {
		return toolError(CodeInvalidArguments, err.Error(), false)
	}
	endLine, err := parseOptionalPositiveInt(args, "end_line")
	if err != nil {
		return toolError(CodeInvalidArguments, err.Error(), false)
	}
	if endLine > 0 && startLine > 0 && endLine < startLine {
		return toolError(CodeInvalidArguments, "Argument 'end_line' must be greater than or equal to 'start_line'.", false)
	}

	ctx := tc.Context
	if ctx == nil {
		ctx = context.Background()
	}

	outBytes, err := tc.Server.opts.RepoCache.Run(ctx, rawRepo, gitArgs, forceFetch)
	if err != nil {
		code := CodeInternal
		if errors.Is(err, repocache.ErrInvalidInput) {
			code = CodeInvalidArguments
		}
		return toolError(code, err.Error(), false)
	}

	out := strings.TrimRight(string(outBytes), "\n")
	if out == "" {
		return toolSuccess("(no output)")
	}
	return toolSuccess(formatRepoGitOutput(out, startLine, endLine))
}

func parseOptionalPositiveInt(args map[string]any, key string) (int, error) {
	raw, exists := args[key]
	if !exists || raw == nil {
		return 0, nil
	}
	switch v := raw.(type) {
	case int:
		if v < 1 {
			return 0, fmt.Errorf("Argument %q must be an integer >= 1.", key)
		}
		return v, nil
	case int64:
		if v < 1 || v > math.MaxInt {
			return 0, fmt.Errorf("Argument %q must be an integer >= 1.", key)
		}
		return int(v), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < 1 || v > float64(math.MaxInt) {
			return 0, fmt.Errorf("Argument %q must be an integer >= 1.", key)
		}
		return int(v), nil
	default:
		return 0, fmt.Errorf("Argument %q must be an integer >= 1.", key)
	}
}

func formatRepoGitOutput(out string, startLine, endLine int) string {
	lines := strings.Split(out, "\n")
	total := len(lines)
	from := 1
	if startLine > 0 {
		from = startLine
	}
	if from > total {
		return fmt.Sprintf("(no output: start_line %d exceeds total %d lines)", from, total)
	}
	to := total
	if endLine > 0 && endLine < to {
		to = endLine
	}

	body := strings.Join(lines[from-1:to], "\n")
	if len(body) <= repoGitMaxBytes {
		if endLine == 0 || to == total {
			return body
		}
		footer := fmt.Sprintf("[lines %d-%d of %d; pass start_line=%d to continue]", from, to, total, to+1)
		if len(body)+1+len(footer) <= repoGitMaxBytes {
			return body + "\n" + footer
		}
	}

	maxHint1 := fmt.Sprintf("Output truncated (showing lines %d-%d of %d). Pass start_line=%d to read more, or narrow the git path/args.", total, total, total, total+1)
	maxHint2 := fmt.Sprintf("Output truncated (line %d of %d exceeds limit). Pass start_line=%d for next line, or narrow the git path/args.", total, total, total+1)
	maxHintLen := max(len(maxHint1), len(maxHint2))
	budget := repoGitMaxBytes - 1 - maxHintLen

	searchEnd := min(budget+1, len(body))
	if nl := strings.LastIndexByte(body[:searchEnd], '\n'); nl >= 0 {
		kept := body[:nl]
		shownEnd := from + strings.Count(kept, "\n")
		hint := fmt.Sprintf("Output truncated (showing lines %d-%d of %d). Pass start_line=%d to read more, or narrow the git path/args.", from, shownEnd, total, shownEnd+1)
		return kept + "\n" + hint
	}

	kept := truncateWorkspaceOutput(body, budget)
	var hint string
	if from < total {
		hint = fmt.Sprintf("Output truncated (line %d of %d exceeds limit). Pass start_line=%d for next line, or narrow the git path/args.", from, total, from+1)
	} else {
		hint = fmt.Sprintf("Output truncated (line %d of %d exceeds limit). Narrow the git path/args.", from, total)
	}
	return kept + "\n" + hint
}
