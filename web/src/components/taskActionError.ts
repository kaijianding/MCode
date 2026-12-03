import { msg } from '../i18n';
import { componentsMessages } from '../i18n/messages/components';

/**
 * 为任务详情操作错误补充超时待确认或版本冲突前缀；其余消息原样返回。
 */
export function actionErrorMessage(
  error: unknown,
  t = msg(componentsMessages)
): string {
  const message = error instanceof Error ? error.message : t.actionFailed;
  if (/状态待确认|status unconfirmed/i.test(message)) return t.statusPendingConfirm(message);
  if (/版本冲突|version conflict/i.test(message)) return t.versionConflict(message);
  return message;
}
