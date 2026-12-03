// Web 远程端 i18n 基础：语言解析、类型安全文案定义与非 React 文案读取。

export type Lang = 'zh-Hans' | 'en';

export type MessageValue = string | ((...args: any[]) => string);

export type MessageMap<T extends Record<string, MessageValue>> = {
  'zh-Hans': T;
  en: { [K in keyof T]: T[K] };
};

export function resolveLang(setting: unknown, navigatorLanguage: string | undefined): Lang {
  if (setting === 'zh-Hans' || setting === 'en') {
    return setting;
  }
  if (typeof navigatorLanguage === 'string' && navigatorLanguage.trim().toLowerCase().startsWith('zh')) {
    return 'zh-Hans';
  }
  return 'en';
}

export function defineMessages<T extends Record<string, MessageValue>>(
  m: { 'zh-Hans': T; en: NoInfer<{ [K in keyof T]: T[K] }> }
): MessageMap<T> {
  return m;
}

let currentLang: Lang = 'zh-Hans';

export function getLang(): Lang {
  return currentLang;
}

export function setLang(lang: Lang): void {
  currentLang = lang;
}

export function msg<T extends Record<string, MessageValue>>(module: MessageMap<T>): T {
  return module[currentLang];
}
