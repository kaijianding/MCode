package store

import (
	"context"
	"testing"
)

// TestGoalOwnerRoundTrip 校验目标创建者标记在创建、查询、列表与更新中都能往返。
func TestGoalOwnerRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := OpenForTest(t)

	steward := Goal{ID: "goal-steward", ProjectID: "proj", Title: "总管建的", Prompt: "p", Status: "planning", Owner: "steward", Policy: map[string]any{}}
	if err := s.CreateGoal(ctx, steward); err != nil {
		t.Fatalf("创建 Goal 失败: %v", err)
	}
	plain := Goal{ID: "goal-plain", ProjectID: "proj", Title: "普通目标", Prompt: "p", Status: "planning", Policy: map[string]any{}}
	if err := s.CreateGoal(ctx, plain); err != nil {
		t.Fatalf("创建 Goal 失败: %v", err)
	}

	got, err := s.GetGoal(ctx, steward.ID)
	if err != nil {
		t.Fatalf("获取 Goal 失败: %v", err)
	}
	if got.Owner != "steward" {
		t.Fatalf("Owner 期望 steward，实际 %q", got.Owner)
	}
	gotPlain, err := s.GetGoal(ctx, plain.ID)
	if err != nil {
		t.Fatalf("获取 Goal 失败: %v", err)
	}
	if gotPlain.Owner != "" {
		t.Fatalf("普通目标 Owner 期望空串，实际 %q", gotPlain.Owner)
	}

	goals, err := s.ListGoals(ctx, "proj")
	if err != nil || len(goals) != 2 {
		t.Fatalf("ListGoals 期望 2 条，实际 %d，错误: %v", len(goals), err)
	}
	owners := map[string]string{}
	for _, g := range goals {
		owners[g.ID] = g.Owner
	}
	if owners["goal-steward"] != "steward" || owners["goal-plain"] != "" {
		t.Fatalf("ListGoals 未带回 owner: %+v", owners)
	}

	got.Owner = "steward"
	got.Title = "总管建的（已更新）"
	updated, err := s.UpdateGoal(ctx, got, got.Revision)
	if err != nil {
		t.Fatalf("UpdateGoal 失败: %v", err)
	}
	if updated.Owner != "steward" {
		t.Fatalf("UpdateGoal 丢失 owner: %q", updated.Owner)
	}
}
