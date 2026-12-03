// i18n 基础与三文件迁移测试。
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:assert
import assert from 'node:assert/strict';
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:fs
import { readdirSync } from 'node:fs';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { RemoteProvider } from '../context/RemoteContext';
import type { RemoteSettingsApi } from '../context/remoteSettingsApi';
import { Header } from '../components/Header';
import { SettingsForm } from '../components/SettingsForm';
import { getSettingsItems, matchSettingsItems } from '../components/settings/settingsIndex';
import { getLang, msg, resolveLang, setLang } from './index';
import { LanguageProvider } from './LanguageProvider';
import { automationMessages } from './messages/automation';
import { commonMessages } from './messages/common';
import { componentsMessages } from './messages/components';
import { composerMessages } from './messages/composer';
import { composerPartsMessages } from './messages/composerParts';
import { filesMessages } from './messages/files';
import { gitMessages } from './messages/git';
import { gitPanelsMessages } from './messages/gitPanels';
import { headerMessages } from './messages/header';
import { kanbanMessages } from './messages/kanban';
import { logicMessages } from './messages/logic';
import { logicContextMessages } from './messages/logicContext';
import { logicUtilsMessages } from './messages/logicUtils';
import { memoryMessages } from './messages/memory';
import { settingsMessages } from './messages/settings';
import { settingsSectionsMessages } from './messages/settingsSections';
import { swarmMessages } from './messages/swarm';
import { threadMessages } from './messages/thread';
import { threadListMessages } from './messages/threadList';
import { threadViewMessages } from './messages/threadView';
import { timelineMessages } from './messages/timeline';

// 1. resolveLang 分支覆盖
assert.equal(resolveLang('', 'en-US'), 'en');
assert.equal(resolveLang(undefined, 'zh-TW'), 'zh-Hans');
assert.equal(resolveLang('en', 'zh-CN'), 'en');
assert.equal(resolveLang('zh-Hans', 'en'), 'zh-Hans');
assert.equal(resolveLang('fr', 'zh-CN'), 'zh-Hans');
assert.equal(resolveLang('', undefined), 'en');

// 2. getLang / setLang / msg
const previousLang = getLang();
try {
  setLang('en');
  assert.equal(getLang(), 'en');
  assert.equal(msg(commonMessages).cancel, 'Cancel');

  setLang('zh-Hans');
  assert.equal(getLang(), 'zh-Hans');
  assert.equal(msg(commonMessages).cancel, '取消');
} finally {
  setLang(previousLang);
}

// 3. 运行时遍历 messages 下所有模块，断言两种语言的键集合与值类型完全相同
const messageModules = {
  'automation.ts': automationMessages,
  'common.ts': commonMessages,
  'components.ts': componentsMessages,
  'composer.ts': composerMessages,
  'composerParts.ts': composerPartsMessages,
  'files.ts': filesMessages,
  'git.ts': gitMessages,
  'gitPanels.ts': gitPanelsMessages,
  'header.ts': headerMessages,
  'kanban.ts': kanbanMessages,
  'logic.ts': logicMessages,
  'logicContext.ts': logicContextMessages,
  'logicUtils.ts': logicUtilsMessages,
  'memory.ts': memoryMessages,
  'settings.ts': settingsMessages,
  'settingsSections.ts': settingsSectionsMessages,
  'swarm.ts': swarmMessages,
  'thread.ts': threadMessages,
  'threadList.ts': threadListMessages,
  'threadView.ts': threadViewMessages,
  'timeline.ts': timelineMessages
} as const;

const messageFiles = readdirSync(new URL('./messages', import.meta.url))
  .filter((name: string) => name.endsWith('.ts'))
  .sort();

assert.deepEqual(
  messageFiles,
  Object.keys(messageModules).sort(),
  'messages/ 目录下的所有模块都应纳入键一致性校验'
);

for (const [file, mod] of Object.entries(messageModules)) {
  const zhKeys = Object.keys(mod['zh-Hans']).sort();
  const enKeys = Object.keys(mod.en).sort();
  assert.deepEqual(enKeys, zhKeys, `${file} 的 zh-Hans 与 en 键集合不一致`);

  const zhRecord = mod['zh-Hans'] as Record<string, unknown>;
  const enRecord = mod.en as Record<string, unknown>;
  for (const key of zhKeys) {
    assert.equal(
      typeof enRecord[key],
      typeof zhRecord[key],
      `${file}.${key} 的值类型在 zh-Hans 与 en 之间不一致`
    );
  }
}

// 4. 英文文案取值断言
assert.equal(settingsMessages.en.language, 'Language');

// 5. 英文渲染 Header
const enHeaderHtml = renderToStaticMarkup(
  React.createElement(
    RemoteProvider,
    null,
    React.createElement(
      LanguageProvider,
      { lang: 'en' },
      React.createElement(Header, {
        activeView: 'sessions',
        onSwitchView: () => {},
        settingsOpen: false,
        onOpenSettings: () => {},
        onCloseSettings: () => {}
      })
    )
  )
);
assert.ok(enHeaderHtml.includes('All Projects'), '英文 Header 应显示 All Projects');
assert.ok(enHeaderHtml.includes('Board'), '英文 Header 应显示 Board');
assert.ok(enHeaderHtml.includes('Automation'), '英文 Header 应显示 Automation');
assert.ok(enHeaderHtml.includes('Settings'), '英文 Header 应显示 Settings');
assert.ok(!enHeaderHtml.includes('全部项目'), '英文 Header 不应包含 全部项目');
assert.ok(!enHeaderHtml.includes('看板'), '英文 Header 不应包含 看板');

// 6. 英文渲染 SettingsForm（appearance 页语言设置项 & writableKeys 控制）
const baseSettingsApi: RemoteSettingsApi = {
  supportsSettings: true,
  snapshot: {
    values: { 'appearance.language': '' },
    writableKeys: ['appearance.language'],
    quickReplies: []
  },
  loading: false,
  loadError: null,
  savingKey: null,
  reload: () => {},
  setValue: async () => null
};

const enAppearanceHtml = renderToStaticMarkup(
  React.createElement(
    LanguageProvider,
    { lang: 'en' },
    React.createElement(SettingsForm, {
      api: baseSettingsApi,
      page: 'appearance'
    })
  )
);
assert.ok(enAppearanceHtml.includes('Language'), '英文外观设置应显示 Language');
assert.ok(enAppearanceHtml.includes('System'), '英文外观设置应显示 System');
assert.ok(enAppearanceHtml.includes('简体中文'), '语言选项应保留 简体中文');
assert.ok(enAppearanceHtml.includes('English'), '语言选项应保留 English');

const oldHostAppearanceHtml = renderToStaticMarkup(
  React.createElement(
    LanguageProvider,
    { lang: 'en' },
    React.createElement(SettingsForm, {
      api: {
        ...baseSettingsApi,
        snapshot: { values: {}, writableKeys: [], quickReplies: [] }
      },
      page: 'appearance'
    })
  )
);
assert.equal(oldHostAppearanceHtml, '', '旧桌面端 writableKeys 无 appearance.language 时不应渲染语言设置');

// 7. settingsIndex 双语搜索
const enItems = getSettingsItems('en');
const zhItems = getSettingsItems('zh-Hans');
assert.ok(
  matchSettingsItems('语言', enItems, 'en').some((hit) => hit.item.id === 'row-appearance-language'),
  '英文界面下用中文 "语言" 应搜到 row-appearance-language'
);
assert.ok(
  matchSettingsItems('Language', zhItems, 'zh-Hans').some((hit) => hit.item.id === 'row-appearance-language'),
  '中文界面下用英文 "Language" 应搜到 row-appearance-language'
);
