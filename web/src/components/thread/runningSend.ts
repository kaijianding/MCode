import { msg } from '../../i18n';
import { threadMessages } from '../../i18n/messages/thread';

export function runningSendParams(isRunning: boolean, isStewardThread: boolean): { whenRunning?: 'queue' } {
  return isRunning && isStewardThread ? { whenRunning: 'queue' } : {};
}

export function runningSubmitLabel(isRunning: boolean, isStewardThread: boolean, insertIntoRunningTurn: boolean): string {
  const t = msg(threadMessages);
  if (!isRunning || isStewardThread) return t.submitSend;
  return insertIntoRunningTurn ? t.submitInsert : t.submitQueue;
}
