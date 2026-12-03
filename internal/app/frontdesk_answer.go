package app

import (
	"context"
	"errors"

	"mcode/internal/locale"
)

// AnswerStewardDecision 将回答交给前台处理。
func (r frontdeskReceiver) AnswerStewardDecision(ctx context.Context, id, answer, by string) error {
	if r.desk == nil {
		return errors.New(locale.T("appFrontdeskUnavailable"))
	}
	return r.desk.AnswerDecision(ctx, id, answer, by)
}
