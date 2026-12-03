// 语言上下文提供者：从远程设置 appearance.language 与浏览器语言解析当前界面语言。

import React, { createContext, useContext, useEffect } from 'react';
import { useRemoteSettingsApi } from '../context/remoteSettingsApi';
import {
  resolveLang,
  setLang,
  type Lang,
  type MessageMap,
  type MessageValue
} from './index';

export const LanguageContext = createContext<Lang>('zh-Hans');

export interface LanguageProviderProps {
  children?: React.ReactNode;
  // 测试可直接传入固定语言覆盖，不依赖远端设置快照。
  lang?: Lang;
}

const FixedLanguageProvider: React.FC<{ lang: Lang; children?: React.ReactNode }> = ({ lang, children }) => {
  // 渲染阶段同步更新模块级语言，确保子组件当次渲染调用 msg() 时已生效。
  setLang(lang);

  useEffect(() => {
    if (typeof document !== 'undefined') {
      document.documentElement.lang = lang === 'zh-Hans' ? 'zh-CN' : 'en';
    }
  }, [lang]);

  return (
    <LanguageContext.Provider value={lang}>
      {children}
    </LanguageContext.Provider>
  );
};

const RemoteLanguageProvider: React.FC<{ children?: React.ReactNode }> = ({ children }) => {
  const { snapshot } = useRemoteSettingsApi();
  const navigatorLanguage = typeof navigator !== 'undefined' ? navigator.language : undefined;
  const lang = resolveLang(snapshot?.values['appearance.language'], navigatorLanguage);
  return <FixedLanguageProvider lang={lang}>{children}</FixedLanguageProvider>;
};

export const LanguageProvider: React.FC<LanguageProviderProps> = ({ children, lang: overrideLang }) => {
  if (overrideLang !== undefined) {
    return <FixedLanguageProvider lang={overrideLang}>{children}</FixedLanguageProvider>;
  }
  return <RemoteLanguageProvider>{children}</RemoteLanguageProvider>;
};

export function useLang(): Lang {
  return useContext(LanguageContext);
}

export function useMessages<T extends Record<string, MessageValue>>(module: MessageMap<T>): T {
  const lang = useLang();
  return module[lang];
}
