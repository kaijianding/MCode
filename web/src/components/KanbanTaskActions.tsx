import { SheetFrame } from './sheet/SheetFrame';
// 看板任务卡片操作：救援（催促 / 打断）与删除的菜单，以及待办列底部的行内快速添加。

import React, { useRef, useState } from 'react';
import { useMessages } from '../i18n/LanguageProvider';
import { commonMessages } from '../i18n/messages/common';
import { componentsMessages } from '../i18n/messages/components';
import type { TaskItem } from '../types/contract';
import { isImeComposing } from '../utils/ime';
import { ArrowPathIcon, CheckCircleIcon, PlusIcon, XMarkIcon } from './Icons';

/** 与桌面端救援菜单一致：进行中或带注意力标记的卡片才提供救援入口。 */
export function kanbanTaskCanRescue(task: TaskItem): boolean {
  return task.status === 'in_progress' || task.attentionFlags.length > 0;
}

/** 运行中的任务不能直接删除：服务端会拒绝，必须先打断会话。 */
export function kanbanTaskNeedsInterrupt(task: TaskItem): boolean {
  return task.status === 'in_progress';
}

interface KanbanTaskActionSheetProps {
  task: TaskItem;
  canDelete: boolean;
  canRescue: boolean;
  busy: boolean;
  busyText: string | null;
  onNudge: () => void;
  onInterrupt: () => void;
  onInterruptAndComplete?: () => void;
  onDelete: () => void;
  onClose: () => void;
}

/** 单张卡片的「更多」菜单：底部弹层收纳救援与删除，避免卡片行里堆按钮。 */
export const KanbanTaskActionSheet: React.FC<KanbanTaskActionSheetProps> = ({
  task,
  canDelete,
  canRescue,
  busy,
  busyText,
  onNudge,
  onInterrupt,
  onInterruptAndComplete,
  onDelete,
  onClose
}) => {
  const t = useMessages(componentsMessages);
  const tc = useMessages(commonMessages);
  const rescue = canRescue && kanbanTaskCanRescue(task);
  const needsInterrupt = kanbanTaskNeedsInterrupt(task);
  // 运行中的任务只能「先打断再删除」；宿主没声明打断能力时不能删除。
  const deletable = canDelete && (!needsInterrupt || canRescue);

  return (
    <SheetFrame onRequestClose={onClose} size="menu" labelledBy="task-actions-title">
        <div className="sheet-handle" aria-hidden="true" />
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="eyebrow">{t.taskActionsEyebrow}</p>
            <h2 id="task-actions-title" className="sheet-title truncate">{task.title}</h2>
            {busy ? (
              <p className="mt-1 text-micro text-status-running">{busyText || t.processingEllipsis}</p>
            ) : needsInterrupt ? (
              <p className="mt-1 text-micro text-muted">
                {canRescue ? t.taskRunningDeleteRescueHint : t.taskRunningDeleteNoRescueHint}
              </p>
            ) : null}
          </div>
          <button
            type="button"
            className="icon-button"
            onClick={onClose}
            aria-label={t.closeTaskMenuAria}
            title={tc.close}
          >
            <XMarkIcon className="h-4 w-4" />
          </button>
        </div>
        <div className="sheet-actions">
          {rescue && (
            <button
              type="button"
              className="sheet-action"
              onClick={onNudge}
              disabled={busy}
              data-host-actionable="true"
            >
              <ArrowPathIcon className="h-4 w-4" />
              <span className="min-w-0 flex-1">
                <span className="block">{t.nudgeAgent}</span>
                <span className="mt-0.5 block text-micro text-muted">{t.nudgeAgentDesc}</span>
              </span>
            </button>
          )}
          {rescue && (
            <button
              type="button"
              className="sheet-action"
              onClick={onInterrupt}
              disabled={busy}
              data-host-actionable="true"
            >
              <XMarkIcon className="h-4 w-4" />
              <span className="min-w-0 flex-1">
                <span className="block">{t.interruptToTodo}</span>
                <span className="mt-0.5 block text-micro text-muted">{t.interruptToTodoDesc}</span>
              </span>
            </button>
          )}
          {rescue && onInterruptAndComplete && ['todo', 'in_progress', 'needs_approval', 'review'].includes(task.status) && (
            <button type="button" className="sheet-action" onClick={onInterruptAndComplete} disabled={busy} data-host-actionable="true">
              <CheckCircleIcon className="h-4 w-4" />
              <span>{t.interruptAndComplete}</span>
            </button>
          )}
          {deletable && (
            <button
              type="button"
              className="sheet-action sheet-action--danger"
              onClick={onDelete}
              disabled={busy}
              data-host-actionable="true"
            >
              <XMarkIcon className="h-4 w-4" />
              <span className="min-w-0 flex-1">
                <span className="block">{t.deleteTask}</span>
                <span className="mt-0.5 block text-micro text-muted">{t.deleteTaskIrreversible}</span>
              </span>
            </button>
          )}
        </div>
      </SheetFrame>
  );
};

interface KanbanQuickAddProps {
  onSubmit: (title: string) => Promise<void>;
}

/** 待办列底部的行内快速添加：回车提交，成功后清空并保持焦点，失败保留输入并提示。 */
export const KanbanQuickAdd: React.FC<KanbanQuickAddProps> = ({ onSubmit }) => {
  const t = useMessages(componentsMessages);
  const [title, setTitle] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  const submit = async () => {
    const value = title.trim();
    if (!value || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      await onSubmit(value);
      // 提交期间用户可能继续输入，只清掉本次提交的内容
      setTitle((current) => (current === value ? '' : current));
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : t.createTaskFailed);
    } finally {
      setSubmitting(false);
      inputRef.current?.focus();
    }
  };

  return (
    <div className="gutter-x pb-2 pt-1">
      <div className="flex min-h-11 items-center gap-2 rounded-mc-md border border-border-subtle bg-card px-2.5">
        <PlusIcon className="h-3.5 w-3.5 shrink-0 text-primary" />
        <input
          ref={inputRef}
          type="text"
          value={title}
          onChange={(event) => setTitle(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              if (isImeComposing(event)) return;
              event.preventDefault();
              void submit();
            }
            if (event.key === 'Escape') {
              setTitle('');
              setError(null);
            }
          }}
          placeholder={t.quickAddTaskPlaceholder}
          aria-label={t.quickAddTaskAria}
          aria-busy={submitting}
          enterKeyHint="done"
          className="min-h-11 min-w-0 flex-1 border-0 bg-transparent text-sm text-foreground outline-none placeholder:text-muted"
        />
        {submitting && <span className="loading-spinner shrink-0" aria-hidden="true" />}
      </div>
      {error && (
        <p className="mt-1 text-micro text-danger" role="alert">{error}</p>
      )}
    </div>
  );
};
