// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:assert
import assert from 'node:assert/strict';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { CreateMenu } from '../app/CreateMenu';
import { CreateSheet } from '../app/CreateSheet';
import { PairingScreen } from '../app/PairingScreen';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ThreadMentionChips } from '../components/composer/ThreadMentionChips';
import { AttentionSettingsRowView } from '../components/settings/AttentionSettingsRowView';
import { MemoryProposalSettingsRowView } from '../components/settings/MemoryProposalSettingsRowView';
import { RemoteProvider } from '../context/RemoteContext';
import { getLang, setLang } from './index';
import { LanguageProvider } from './LanguageProvider';

function renderEn(node: React.ReactElement): string {
  return renderToStaticMarkup(
    React.createElement(LanguageProvider, { lang: 'en' }, node)
  );
}

// 1. settings/AttentionSettingsRowView
const attentionHtml = renderEn(
  React.createElement(AttentionSettingsRowView, {
    unresolvedCount: 12,
    onOpen: () => {}
  })
);
assert.ok(attentionHtml.includes('Attention'), '英文 AttentionSettingsRowView 应显示 Attention');
assert.ok(attentionHtml.includes('Attention items'), '英文 AttentionSettingsRowView 应显示 Attention items');
assert.ok(attentionHtml.includes('Open'), '英文 AttentionSettingsRowView 应显示 Open');
assert.ok(!/[\u4e00-\u9fff]/.test(attentionHtml), '英文 AttentionSettingsRowView 不应包含中文');

// 2. settings/MemoryProposalSettingsRowView
const memoryRowHtml = renderEn(
  React.createElement(MemoryProposalSettingsRowView, {
    pendingCount: 3,
    onOpen: () => {}
  })
);
assert.ok(memoryRowHtml.includes('Memory'), '英文 MemoryProposalSettingsRowView 应显示 Memory');
assert.ok(
  memoryRowHtml.includes('Memory proposals'),
  '英文 MemoryProposalSettingsRowView 应显示 Memory proposals'
);
assert.ok(memoryRowHtml.includes('Open'), '英文 MemoryProposalSettingsRowView 应显示 Open');
assert.ok(!/[\u4e00-\u9fff]/.test(memoryRowHtml), '英文 MemoryProposalSettingsRowView 不应包含中文');

// 3. ConfirmDialog
const confirmHtml = renderEn(
  React.createElement(ConfirmDialog, {
    isOpen: true,
    title: 'Delete item',
    message: 'Continue?',
    withFeedbackInput: true,
    onConfirm: () => {},
    onCancel: () => {}
  })
);
assert.ok(confirmHtml.includes('Confirm'), '英文 ConfirmDialog 应显示默认确认文案 Confirm');
assert.ok(confirmHtml.includes('Cancel'), '英文 ConfirmDialog 应显示默认取消文案 Cancel');
assert.ok(confirmHtml.includes('Revision feedback:'), '英文 ConfirmDialog 应显示反馈标签');
assert.ok(!/[\u4e00-\u9fff]/.test(confirmHtml), '英文 ConfirmDialog 不应包含中文');

// 4. composer/ThreadMentionChips
const mentionsHtml = renderEn(
  React.createElement(ThreadMentionChips, {
    mentions: [{ threadID: 't-1', title: '' }],
    onRemove: () => {}
  })
);
assert.ok(mentionsHtml.includes('Untitled Chat'), '英文 ThreadMentionChips 应显示 Untitled Chat');
assert.ok(
  mentionsHtml.includes('Remove mention Untitled Chat'),
  '英文 ThreadMentionChips 应显示 Remove mention Untitled Chat'
);
assert.ok(!/[\u4e00-\u9fff]/.test(mentionsHtml), '英文 ThreadMentionChips 不应包含中文');

// 5. PairingScreen
// RemoteProvider 在挂载前从模块级语言读取初始凭据提示（Node 测试桩只有 window 无 localStorage），需同步设置模块语言。
const previousLang = getLang();
let pairingHtml = '';
try {
  setLang('en');
  pairingHtml = renderToStaticMarkup(
    React.createElement(
      RemoteProvider,
      null,
      React.createElement(LanguageProvider, { lang: 'en' }, React.createElement(PairingScreen))
    )
  );
} finally {
  setLang(previousLang);
}
assert.ok(pairingHtml.includes('Connect your Mac'), '英文 PairingScreen 应显示 Connect your Mac');
assert.ok(pairingHtml.includes('Pairing code or link'), '英文 PairingScreen 应显示 Pairing code or link');
assert.ok(pairingHtml.includes('Remember this device'), '英文 PairingScreen 应显示 Remember this device');
assert.ok(!/[\u4e00-\u9fff]/.test(pairingHtml), '英文 PairingScreen 不应包含中文');

// 6. CreateMenu
const createMenuHtml = renderEn(
  React.createElement(CreateMenu, {
    split: false,
    fabMenuOpen: true,
    setFabMenuOpen: () => {},
    handleNewThread: () => {},
    canCreateTask: true,
    canCreateGoal: true,
    kanbanWritesBlocked: false,
    setCreateKind: () => {},
    setCreateTitle: () => {},
    setCreateNotes: () => {},
    setCreateError: () => {}
  })
);
assert.ok(createMenuHtml.includes('New Chat'), '英文 CreateMenu 应显示 New Chat');
assert.ok(createMenuHtml.includes('New Task'), '英文 CreateMenu 应显示 New Task');
assert.ok(createMenuHtml.includes('New Goal'), '英文 CreateMenu 应显示 New Goal');
assert.ok(!/[\u4e00-\u9fff]/.test(createMenuHtml), '英文 CreateMenu 不应包含中文');

// 7. CreateSheet
const createSheetHtml = renderEn(
  React.createElement(CreateSheet, {
    createKind: 'task',
    setCreateKind: () => {},
    createBusy: false,
    createProjectID: '',
    setCreateProjectID: () => {},
    projects: [{ id: 'p-1', name: 'Demo' }],
    createTitle: '',
    setCreateTitle: () => {},
    createNotes: '',
    setCreateNotes: () => {},
    createError: null,
    kanbanWritesBlocked: false,
    submitCreate: () => {}
  })
);
assert.ok(createSheetHtml.includes('Board'), '英文 CreateSheet 应显示 Board');
assert.ok(createSheetHtml.includes('New Task'), '英文 CreateSheet 应显示 New Task');
assert.ok(createSheetHtml.includes('Select a project'), '英文 CreateSheet 应显示 Select a project');
assert.ok(!/[\u4e00-\u9fff]/.test(createSheetHtml), '英文 CreateSheet 不应包含中文');
