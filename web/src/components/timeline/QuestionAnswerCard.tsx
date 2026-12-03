import React from 'react';
import { useMessages } from '../../i18n/LanguageProvider';
import { timelineMessages } from '../../i18n/messages/timeline';
import { CheckCircleIcon, EllipsisHorizontalIcon } from '../Icons';
import type { QuestionAnswerRecord } from '../../utils/questionAnswer';

// 已答复提问卡片：与桌面端 internal/ui/timeline_answered_question.go 的紧凑卡片对齐。
// 每题一行问题、一行答案；整次跳过时只显示一行「已跳过」。

interface QuestionAnswerCardProps {
  record: QuestionAnswerRecord;
}

export const QuestionAnswerCard: React.FC<QuestionAnswerCardProps> = ({ record }) => {
  const t = useMessages(timelineMessages);
  return (
    <div className="mb-4 min-w-0 space-y-2.5 rounded-2xl border border-[var(--border)] bg-[var(--card)] p-3.5 text-[var(--foreground)]">
      {record.skipped ? (
        <div className="flex items-center gap-2 text-mc-body text-[var(--foreground-muted)]">
          <EllipsisHorizontalIcon className="h-3.5 w-3.5 shrink-0" />
          <span>{t.skipped}</span>
        </div>
      ) : (
        <>
          <div className="flex items-center gap-2">
            <CheckCircleIcon className="h-3.5 w-3.5 shrink-0 text-[var(--primary)]" />
            <span className="text-mc-body font-semibold">{t.questionTitle}</span>
          </div>
          {record.items.map((item, index) => (
            <div key={`${index}-${item.question}`} className="min-w-0 space-y-1">
              <div className="flex items-start gap-2 text-mc-body">
                <span className="shrink-0 font-semibold text-[var(--foreground-muted)]">{t.questionLabel}</span>
                <span className="min-w-0 break-words text-[var(--foreground-muted)]">
                  {item.question || t.noQuestionText}
                </span>
              </div>
              <div className="flex items-start gap-2 text-mc-body">
                <span className="shrink-0 font-semibold text-[var(--primary)]">{t.answerLabel}</span>
                {item.answers.length === 0 ? (
                  <span className="min-w-0 italic text-[var(--foreground-muted)]">{t.unanswered}</span>
                ) : item.answers.length === 1 ? (
                  <span className="min-w-0 break-words">{item.answers[0]}</span>
                ) : (
                  <ul className="min-w-0 list-disc space-y-0.5 pl-4">
                    {item.answers.map((answer, answerIndex) => (
                      <li key={`${answerIndex}-${answer}`} className="break-words">
                        {answer}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </div>
          ))}
        </>
      )}
    </div>
  );
};
