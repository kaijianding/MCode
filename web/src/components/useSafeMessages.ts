import { msg, type MessageMap, type MessageValue } from '../i18n';
import { useMessages } from '../i18n/LanguageProvider';

export function useSafeMessages<T extends Record<string, MessageValue>>(module: MessageMap<T>): T {
  try {
    return useMessages(module) ?? msg(module);
  } catch {
    return msg(module);
  }
}
