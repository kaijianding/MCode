// 会话页纯工具函数：未决动作判定、队列分组 ID、关联任务列名、子代理耗时与状态展示。

import { msg } from '../../i18n';
import { threadMessages } from '../../i18n/messages/thread';
import type { RemoteFollowUp } from '../../types/contract';
import type { RemoteThreadAction } from '../../context/RemoteContext';
import { kanbanColumnLabel } from '../../utils/taskStatus';

export function isUnresolvedAction(action?: RemoteThreadAction | null): boolean {
  return Boolean(
    action &&
      (action.state === 'submitting' || action.state === 'pending' || action.state === 'unknown')
  );
}

export function queueGroupID(followUp: RemoteFollowUp): string {
  return followUp.bundleID ?? followUp.id;
}

export function linkedTaskColumnLabel(value: string): string {
  return kanbanColumnLabel(value);
}

export function getHelperStatusDisplay(status?: string, t = msg(threadMessages)): { label: string; className: string } {
  switch (status) {
    case 'running':
      return { label: t.helperStatusRunning, className: 'text-sky-600 dark:text-sky-400 font-semibold' };
    case 'completed':
      return { label: t.helperStatusCompleted, className: 'text-slate-600 dark:text-zinc-300 font-medium' };
    case 'failed':
      return { label: t.helperStatusFailed, className: 'text-rose-600 dark:text-rose-400 font-semibold' };
    case 'stopped':
      return { label: t.helperStatusStopped, className: 'text-[var(--foreground-muted)] font-normal' };
    default:
      return { label: status || t.helperStatusUnknown, className: 'text-[var(--foreground-muted)] font-normal' };
  }
}
