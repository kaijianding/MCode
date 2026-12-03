import type { Task } from '../types/generated';
import { msg } from '../i18n';
import { componentsMessages } from '../i18n/messages/components';

type ContextTask = Pick<Task, 'status' | 'resultSummary' | 'waitKind' | 'wakeAt'>;

export function taskContextDetail(task: ContextTask, t = msg(componentsMessages)): string {
  if (task.status !== 'waiting') return task.resultSummary?.trim() ?? '';

  const reason = task.waitKind === 'human' ? t.waitReasonHuman
    : task.waitKind === 'machine' ? t.waitReasonMachine
    : task.waitKind === 'children' ? t.waitReasonChildren
    : '';
  if (!task.wakeAt) return reason;

  const wake = new Date(task.wakeAt);
  if (Number.isNaN(wake.getTime())) return reason;
  const now = new Date();
  const time = `${String(wake.getHours()).padStart(2, '0')}:${String(wake.getMinutes()).padStart(2, '0')}`;
  const sameDay = wake.getFullYear() === now.getFullYear()
    && wake.getMonth() === now.getMonth() && wake.getDate() === now.getDate();
  const formatted = sameDay ? time : t.monthDayTime(wake.getMonth() + 1, wake.getDate(), time);
  return [reason, formatted].filter(Boolean).join(' · ');
}
