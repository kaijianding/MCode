// 会话页纯工具函数：未决动作判定、队列分组 ID、关联任务列名、子代理耗时与状态展示。

import { msg } from '../../i18n';
import { threadMessages } from '../../i18n/messages/thread';
import type { RemoteFollowUp } from '../../types/contract';
import type { RemoteThreadAction } from '../../context/RemoteContext';
import type { RemoteSwarmBee } from '../../types/swarm';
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

export function formatHelperDuration(seconds: number): string {
  const t = msg(threadMessages);
  if (seconds < 60) return t.helperDurationSeconds(seconds);
  const mins = Math.floor(seconds / 60);
  const remainingSecs = seconds % 60;
  if (mins < 60) return t.helperDurationMinutes(mins, remainingSecs);
  const hours = Math.floor(mins / 60);
  const remainingMins = mins % 60;
  return t.helperDurationHours(hours, remainingMins);
}

export function getHelperDurationText(bee?: RemoteSwarmBee, nowMs = Date.now()): string {
  if (!bee?.startedAt) return '';
  const startMs = new Date(bee.startedAt).getTime();
  if (Number.isNaN(startMs)) return '';
  const t = msg(threadMessages);

  if (bee.status === 'running') {
    const elapsedSecs = Math.max(0, Math.floor((nowMs - startMs) / 1000));
    return t.helperElapsed(formatHelperDuration(elapsedSecs));
  }

  if (bee.finishedAt) {
    const finishMs = new Date(bee.finishedAt).getTime();
    if (!Number.isNaN(finishMs)) {
      const durationSecs = Math.max(0, Math.floor((finishMs - startMs) / 1000));
      return t.helperDuration(formatHelperDuration(durationSecs));
    }
  }

  return '';
}

export function getHelperStatusDisplay(status?: string): { label: string; className: string } {
  const t = msg(threadMessages);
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
