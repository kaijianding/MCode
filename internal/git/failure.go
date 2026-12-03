package git

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"mcode/internal/locale"
	"mcode/internal/redact"
)

type FailureKind string

const (
	FailureAuthentication FailureKind = "authentication"
	FailureHostKey        FailureKind = "host_key"
	FailureNetwork        FailureKind = "network"
	FailureRejected       FailureKind = "rejected"
	FailureDiverged       FailureKind = "diverged"
	FailureLease          FailureKind = "lease"
	FailureProtected      FailureKind = "protected"
	FailureNoUpstream     FailureKind = "no_upstream"
	FailureDetachedHead   FailureKind = "detached_head"
	FailureHook           FailureKind = "hook"
	FailureIndexLock      FailureKind = "index_lock"
	FailureConflict       FailureKind = "conflict"
	FailureWorktree       FailureKind = "worktree"
	FailureCanceled       FailureKind = "canceled"
	FailureOther          FailureKind = "other"
)

type Failure struct {
	Kind                FailureKind
	Title, Hint, Detail string
}

var gitErrorPrefix = regexp.MustCompile(`(?s)^.*?git [^:]+: exit status \d+:\s*`)

func ClassifyError(err error) Failure {
	if err == nil {
		return Failure{}
	}
	detail := redact.Secrets(gitErrorPrefix.ReplaceAllString(err.Error(), ""))
	s := strings.ToLower(detail)
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(s, p) {
				return true
			}
		}
		return false
	}
	f := Failure{Kind: FailureOther, Title: locale.T("coreGitFailOtherTitle"), Hint: locale.T("coreGitFailOtherHint"), Detail: detail}
	switch {
	case errors.Is(err, context.Canceled):
		f.Kind, f.Title, f.Hint = FailureCanceled, locale.T("coreGitFailCanceledTitle"), locale.T("coreGitFailCanceledHint")
	case has("stale info"):
		f.Kind, f.Title, f.Hint = FailureLease, locale.T("coreGitFailLeaseTitle"), locale.T("coreGitFailLeaseHint")
	case has("protected branch", "protected branch hook declined", "gh006", "gh013"):
		f.Kind, f.Title, f.Hint = FailureProtected, locale.T("coreGitFailProtectedTitle"), locale.T("coreGitFailProtectedHint")
	case has("host key verification failed", "remote host identification has changed", "host key is unknown", "no matching host key"):
		f.Kind, f.Title, f.Hint = FailureHostKey, locale.T("coreGitFailHostKeyTitle"), locale.T("coreGitFailHostKeyHint")
	case has("authentication failed", "permission denied (publickey)", "could not read username", "invalid username or password", "access denied"):
		f.Kind, f.Title, f.Hint = FailureAuthentication, locale.T("coreGitFailAuthTitle"), locale.T("coreGitFailAuthHint")
	case has("could not resolve host", "network is unreachable", "connection timed out", "connection refused", "unable to access", "operation timed out"):
		f.Kind, f.Title, f.Hint = FailureNetwork, locale.T("coreGitFailNetworkTitle"), locale.T("coreGitFailNetworkHint")
	case has("no upstream", "no tracking information", "没有配置上游", "has no upstream branch"):
		f.Kind, f.Title, f.Hint = FailureNoUpstream, locale.T("coreGitFailNoUpstreamTitle"), locale.T("coreGitFailNoUpstreamHint")
	case has("detached head", "分离 head"):
		f.Kind, f.Title, f.Hint = FailureDetachedHead, locale.T("coreGitFailDetachedHeadTitle"), locale.T("coreGitFailDetachedHeadHint")
	case has("index.lock", "another git process seems to be running"):
		f.Kind, f.Title, f.Hint = FailureIndexLock, locale.T("coreGitFailIndexLockTitle"), locale.T("coreGitFailIndexLockHint")
	case has("unmerged files", "unmerged paths", "resolve your current index first", "未解决的冲突", "unresolved conflict"):
		f.Kind, f.Title, f.Hint = FailureConflict, locale.T("coreGitFailConflictTitle"), locale.T("coreGitFailConflictHint")
	case has("would be overwritten", "would be lost", "your local changes to the following files"):
		f.Kind, f.Title, f.Hint = FailureWorktree, locale.T("coreGitFailWorktreeTitle"), locale.T("coreGitFailWorktreeHint")
	case has("pre-commit", "pre-push", "commit-msg", "hook declined", "hook failed"):
		f.Kind, f.Title, f.Hint = FailureHook, locale.T("coreGitFailHookTitle"), locale.T("coreGitFailHookHint")
	case has("non-fast-forward", "fetch first", "[rejected]", "failed to push some refs"):
		f.Kind, f.Title, f.Hint = FailureRejected, locale.T("coreGitFailRejectedTitle"), locale.T("coreGitFailRejectedHint")
	case has("not possible to fast-forward", "divergent branches", "have diverged"):
		f.Kind, f.Title, f.Hint = FailureDiverged, locale.T("coreGitFailDivergedTitle"), locale.T("coreGitFailDivergedHint")
	}
	return f
}
