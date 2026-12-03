package quota

import (
	"errors"
	"strings"
	"time"

	"mcode/internal/locale"
)

// ErrForbidden 表示账号受限或被封禁。
var ErrForbidden = errors.New("agy: forbidden")

// ForbiddenError 附带上游返回的具体封禁/受限原因文本。
type ForbiddenError struct {
	Reason string
}

func (e *ForbiddenError) Error() string {
	if e.Reason != "" {
		return "agy: forbidden: " + e.Reason
	}
	return "agy: forbidden"
}

// Is 支持 errors.Is(err, ErrForbidden) 成立。
func (e *ForbiddenError) Is(target error) bool {
	return target == ErrForbidden
}

// Bucket 描述单一配额窗口或具体模型的额度快照（accounts 无关）。
type Bucket struct {
	UsedPercent float64
	ResetAt     time.Time
}

// Result 包含额度拉取的最终综合结果。
type Result struct {
	Email     string
	Name      string
	ProjectID string
	Tier      string
	Groups    map[string]Bucket
}

type rawQuotaInfo struct {
	RemainingFraction *float64 `json:"remainingFraction"`
	RemainingSnake    *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"resetTime"`
	ResetTimeSnake    string   `json:"reset_time"`
}

func (q *rawQuotaInfo) hasFraction() bool {
	return q != nil && (q.RemainingFraction != nil || q.RemainingSnake != nil)
}

func (q *rawQuotaInfo) fraction() float64 {
	if q == nil {
		return 0
	}
	if q.RemainingFraction != nil {
		return *q.RemainingFraction
	}
	if q.RemainingSnake != nil {
		return *q.RemainingSnake
	}
	return 0
}

func (q *rawQuotaInfo) reset() string {
	if q == nil {
		return ""
	}
	if q.ResetTime != "" {
		return q.ResetTime
	}
	return q.ResetTimeSnake
}

type summaryResp struct {
	Groups []rawSummaryGroup `json:"groups"`
}

type rawSummaryGroup struct {
	DisplayName string             `json:"displayName"`
	Buckets     []rawSummaryBucket `json:"buckets"`
}

type rawSummaryBucket struct {
	BucketID          string   `json:"bucketId"`
	BucketIDSnake     string   `json:"bucket_id"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remainingFraction"`
	RemainingSnake    *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"resetTime"`
	ResetTimeSnake    string   `json:"reset_time"`
}

type modelQuota struct {
	usedPercent float64
	resetAt     time.Time
}

func extractForbiddenReason(body string) string {
	if strings.Contains(body, "TOS_VIOLATION") {
		return locale.T("provAgyForbiddenTosViolation")
	}
	if strings.Contains(body, "USER_INELIGIBLE") {
		return locale.T("provAgyForbiddenUserIneligible")
	}
	if strings.Contains(body, "TERMS_NOT_ACCEPTED") {
		return locale.T("provAgyForbiddenTermsNotAccepted")
	}
	if strings.Contains(body, "PERMISSION_DENIED") {
		return locale.T("provAgyForbiddenPermissionDenied")
	}
	if strings.Contains(body, "RESOURCE_EXHAUSTED") {
		return locale.T("provAgyForbiddenResourceExhausted")
	}
	return locale.T("provAgyForbiddenGeneric")
}

// checkForbiddenBody 仅在明确命中账号封禁或条款限制标记时返回 *ForbiddenError，
// 避免普通权限或瞬时错误永久停用账号。
func checkForbiddenBody(body []byte) error {
	text := string(body)
	if strings.Contains(text, "TOS_VIOLATION") ||
		strings.Contains(text, "USER_INELIGIBLE") ||
		strings.Contains(text, "TERMS_NOT_ACCEPTED") {
		return &ForbiddenError{Reason: extractForbiddenReason(text)}
	}
	return nil
}

func calcUsedPercent(fraction float64) float64 {
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	return (1.0 - fraction) * 100.0
}

func parseResetTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	return time.Time{}
}

// buildQuotaGroups 将分组摘要与各模型 5h 额度融合为统一的 Groups 映射：
// - 分组 5h 键 = displayName，7d 键 = displayName + " 7d"
// - 缺失分组 5h 时，用组内模型的最大 UsedPercent 回填
// - 具体模型键 = 模型名，UsedPercent 取模型自身与所属分组 5h 的较大值
func buildQuotaGroups(summaryGroups []rawSummaryGroup, modelsParsed map[string]modelQuota) map[string]Bucket {
	groups := make(map[string]Bucket)

	for _, g := range summaryGroups {
		groupName := g.DisplayName
		if groupName == "" {
			continue
		}
		for _, b := range g.Buckets {
			if b.RemainingFraction == nil && b.RemainingSnake == nil {
				continue
			}
			bid := strings.ToLower(b.BucketID)
			if bid == "" {
				bid = strings.ToLower(b.BucketIDSnake)
			}
			win := strings.ToLower(b.Window)
			frac := 0.0
			if b.RemainingFraction != nil {
				frac = *b.RemainingFraction
			} else if b.RemainingSnake != nil {
				frac = *b.RemainingSnake
			}
			resetStr := b.ResetTime
			if resetStr == "" {
				resetStr = b.ResetTimeSnake
			}
			resetAt := parseResetTime(resetStr)
			used := calcUsedPercent(frac)

			if strings.Contains(win, "7d") || strings.Contains(bid, "7d") || strings.Contains(win, "week") || strings.Contains(bid, "week") {
				groups[groupName+" 7d"] = Bucket{
					UsedPercent: used,
					ResetAt:     resetAt,
				}
			} else if strings.Contains(win, "5h") || strings.Contains(bid, "5h") || strings.Contains(win, "hour") {
				groups[groupName] = Bucket{
					UsedPercent: used,
					ResetAt:     resetAt,
				}
			}
		}
	}

	type groupModelStat struct {
		maxUsed float64
		resetAt time.Time
		found   bool
	}
	groupStats := make(map[string]*groupModelStat)
	for modelName, mp := range modelsParsed {
		gName := ModelGroup(modelName)
		stat, ok := groupStats[gName]
		if !ok {
			stat = &groupModelStat{}
			groupStats[gName] = stat
		}
		if !stat.found || mp.usedPercent > stat.maxUsed {
			stat.maxUsed = mp.usedPercent
			stat.resetAt = mp.resetAt
			stat.found = true
		}
	}

	for gName, stat := range groupStats {
		if _, has5h := groups[gName]; !has5h && stat.found {
			groups[gName] = Bucket{
				UsedPercent: stat.maxUsed,
				ResetAt:     stat.resetAt,
			}
		}
	}

	for modelName, mp := range modelsParsed {
		gName := ModelGroup(modelName)
		finalUsed := mp.usedPercent
		finalReset := mp.resetAt

		if g5h, ok := groups[gName]; ok {
			if g5h.UsedPercent > finalUsed {
				finalUsed = g5h.UsedPercent
			}
			if finalReset.IsZero() && !g5h.ResetAt.IsZero() {
				finalReset = g5h.ResetAt
			}
		}

		groups[modelName] = Bucket{
			UsedPercent: finalUsed,
			ResetAt:     finalReset,
		}
	}

	return groups
}
