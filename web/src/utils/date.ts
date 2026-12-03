// 格式化 ISO8601 日期时间显示

import { msg } from '../i18n';
import { logicUtilsMessages } from '../i18n/messages/logicUtils';

export function formatRelativeTime(isoString: string): string {
  if (!isoString) return '';
  const date = new Date(isoString);
  if (isNaN(date.getTime())) return isoString;

  const now = new Date();
  const diffMs = now.getTime() - date.getTime();
  const diffSec = Math.floor(diffMs / 1000);
  const diffMin = Math.floor(diffSec / 60);
  const diffHour = Math.floor(diffMin / 60);
  const diffDay = Math.floor(diffHour / 24);

  const m = msg(logicUtilsMessages);
  if (diffSec < 30) return m.justNow;
  if (diffSec < 60) return m.secondsAgo(diffSec);
  if (diffMin < 60) return m.minutesAgo(diffMin);
  if (diffHour < 24) return m.hoursAgo(diffHour);
  if (diffDay === 1) {
    const hours = date.getHours().toString().padStart(2, '0');
    const minutes = date.getMinutes().toString().padStart(2, '0');
    return m.yesterdayTime(`${hours}:${minutes}`);
  }

  const month = (date.getMonth() + 1).toString().padStart(2, '0');
  const day = date.getDate().toString().padStart(2, '0');
  const hours = date.getHours().toString().padStart(2, '0');
  const minutes = date.getMinutes().toString().padStart(2, '0');
  return `${month}-${day} ${hours}:${minutes}`;
}
