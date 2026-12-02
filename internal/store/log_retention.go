package store

import (
	"context"
	"fmt"
	"time"
)

// LogPruneReport 记录一次日志类表清理各自删除的行数。
type LogPruneReport struct {
	SwarmReports     int64
	AttentionEvents  int64
	StewardDecisions int64
	AutomationRuns   int64
}

// PruneLogs 在单个事务内按截止时间 before 清理 4 张只增不减的日志表。
// 未消解的待处理事件、open 状态的总管决策、未结束的自动化运行及每个自动化最新一条运行记录均会保留。
func (s *Store) PruneLogs(ctx context.Context, before time.Time) (LogPruneReport, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LogPruneReport{}, fmt.Errorf("begin prune logs tx: %w", err)
	}
	defer tx.Rollback()

	cutoff := formatTime(before)
	var report LogPruneReport

	res, err := tx.ExecContext(ctx, `DELETE FROM swarm_reports WHERE created_at < ?`, cutoff)
	if err != nil {
		return LogPruneReport{}, fmt.Errorf("prune swarm_reports: %w", err)
	}
	if report.SwarmReports, err = res.RowsAffected(); err != nil {
		return LogPruneReport{}, fmt.Errorf("swarm_reports rows affected: %w", err)
	}

	res, err = tx.ExecContext(ctx, `DELETE FROM attention_events WHERE resolved_at IS NOT NULL AND resolved_at < ?`, cutoff)
	if err != nil {
		return LogPruneReport{}, fmt.Errorf("prune attention_events: %w", err)
	}
	if report.AttentionEvents, err = res.RowsAffected(); err != nil {
		return LogPruneReport{}, fmt.Errorf("attention_events rows affected: %w", err)
	}

	res, err = tx.ExecContext(ctx, `DELETE FROM steward_decisions WHERE status <> ? AND updated_at < ?`, DecisionStatusOpen, cutoff)
	if err != nil {
		return LogPruneReport{}, fmt.Errorf("prune steward_decisions: %w", err)
	}
	if report.StewardDecisions, err = res.RowsAffected(); err != nil {
		return LogPruneReport{}, fmt.Errorf("steward_decisions rows affected: %w", err)
	}

	// internal/automation/service.go 通过 LIMIT 1 读取某自动化的最新运行记录，因此保留每个 automation_id 最新的一行；
	// 两边均用 rtrim(..., 'Z') 对齐可能不带 'Z' 后缀的历史时间戳。
	res, err = tx.ExecContext(ctx, `
		DELETE FROM automation_runs
		WHERE finished_at IS NOT NULL
		  AND rtrim(started_at, 'Z') < rtrim(?, 'Z')
		  AND id != (
		      SELECT r2.id
		      FROM automation_runs r2
		      WHERE r2.automation_id = automation_runs.automation_id
		      ORDER BY rtrim(r2.started_at, 'Z') DESC, r2.rowid DESC
		      LIMIT 1
		  )
	`, cutoff)
	if err != nil {
		return LogPruneReport{}, fmt.Errorf("prune automation_runs: %w", err)
	}
	if report.AutomationRuns, err = res.RowsAffected(); err != nil {
		return LogPruneReport{}, fmt.Errorf("automation_runs rows affected: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return LogPruneReport{}, fmt.Errorf("commit prune logs: %w", err)
	}
	return report, nil
}
