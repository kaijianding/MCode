package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type usageOutput struct {
	Status  string `json:"status"`
	Command struct {
		Data struct {
			Groups []struct {
				Name    string `json:"name"`
				Buckets []struct {
					ID                string   `json:"id"`
					Window            string   `json:"window"`
					RemainingFraction *float64 `json:"remaining_fraction"`
					ResetTime         string   `json:"reset_time"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

// ParseUsageJSON 解析 `agy usage --output-format json` 的输出，键与 buildQuotaGroups 一致：
// 5h 键是分组名，周额度键是分组名 + " 7d"；缺 remaining_fraction 的桶视为未知并跳过，不当成 0。
func ParseUsageJSON(data []byte) (Result, error) {
	var out usageOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return Result{}, fmt.Errorf("agy: parse usage output: %w", err)
	}
	if !strings.EqualFold(out.Status, "SUCCESS") {
		return Result{}, fmt.Errorf("agy: usage status %q", out.Status)
	}
	var groups []rawSummaryGroup
	for _, g := range out.Command.Data.Groups {
		rg := rawSummaryGroup{DisplayName: g.Name}
		for _, b := range g.Buckets {
			rg.Buckets = append(rg.Buckets, rawSummaryBucket{
				BucketIDSnake:  b.ID,
				Window:         b.Window,
				RemainingSnake: b.RemainingFraction,
				ResetTimeSnake: b.ResetTime,
			})
		}
		groups = append(groups, rg)
	}
	res := Result{Groups: buildQuotaGroups(groups, nil)}
	if len(res.Groups) == 0 {
		return Result{}, errors.New("agy: usage output has no quota buckets")
	}
	return res, nil
}
