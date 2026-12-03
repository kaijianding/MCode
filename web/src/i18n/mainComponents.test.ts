// 主组件（ThreadList、KanbanBoard、ThreadComposer、GitStatusSheet、ThreadView）i18n 渲染与复数校验测试。
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:assert
import assert from 'node:assert/strict';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { RemoteProvider } from '../context/RemoteContext';
import type { RemoteThreadSummary } from '../types/contract';
import { GitStatusSheetBody } from '../components/GitStatusSheet';
import { KanbanBoard } from '../components/KanbanBoard';
import { ThreadComposer } from '../components/ThreadComposer';
import { ThreadList } from '../components/ThreadList';
import { ThreadView } from '../components/ThreadView';
import { LanguageProvider } from './LanguageProvider';
import { composerMessages } from './messages/composer';
import { gitMessages } from './messages/git';
import { kanbanMessages } from './messages/kanban';
import { threadListMessages } from './messages/threadList';
import { threadViewMessages } from './messages/threadView';

// 1. 英文渲染 ThreadList
const enThreadListHtml = renderToStaticMarkup(
  React.createElement(
    RemoteProvider,
    null,
    React.createElement(
      LanguageProvider,
      { lang: 'en' },
      React.createElement(ThreadList, {
        projectID: null,
        onSelectThread: () => {},
        onCreateDraft: () => {}
      })
    )
  )
);
assert.ok(enThreadListHtml.includes('No chats yet'), '英文 ThreadList 空态应显示 No chats yet');
assert.ok(
  enThreadListHtml.includes('Start a chat on Mac and it will appear here in real time.'),
  '英文 ThreadList 空态引导应显示英文'
);
assert.ok(!enThreadListHtml.includes('还没有会话'), '英文 ThreadList 不应包含 还没有会话');
assert.ok(!enThreadListHtml.includes('会话筛选'), '英文 ThreadList 不应包含 会话筛选');

// 2. 英文渲染 KanbanBoard
const enKanbanHtml = renderToStaticMarkup(
  React.createElement(
    RemoteProvider,
    null,
    React.createElement(
      LanguageProvider,
      { lang: 'en' },
      React.createElement(KanbanBoard, {})
    )
  )
);
assert.ok(enKanbanHtml.includes('Group by goal'), '英文 KanbanBoard 应显示 Group by goal');
assert.ok(enKanbanHtml.includes('Filter tasks or goals'), '英文 KanbanBoard 应显示 Filter tasks or goals');
assert.ok(enKanbanHtml.includes('Needs You'), '英文 KanbanBoard 应显示 Needs You');
assert.ok(enKanbanHtml.includes('In Review'), '英文 KanbanBoard 应显示 In Review');
assert.ok(enKanbanHtml.includes('Steward'), '英文 KanbanBoard 应显示 Steward');
assert.ok(enKanbanHtml.includes('Loading board…'), '英文 KanbanBoard 应显示 Loading board…');
assert.ok(!enKanbanHtml.includes('按目标分组'), '英文 KanbanBoard 不应包含 按目标分组');
assert.ok(!enKanbanHtml.includes('筛选任务或目标'), '英文 KanbanBoard 不应包含 筛选任务或目标');
assert.ok(!enKanbanHtml.includes('待你处理'), '英文 KanbanBoard 不应包含 待你处理');
assert.ok(!enKanbanHtml.includes('待审阅'), '英文 KanbanBoard 不应包含 待审阅');
assert.ok(!enKanbanHtml.includes('正在加载看板…'), '英文 KanbanBoard 不应包含 正在加载看板…');

// 3. 英文渲染 ThreadComposer
const enComposerHtml = renderToStaticMarkup(
  React.createElement(
    RemoteProvider,
    null,
    React.createElement(
      LanguageProvider,
      { lang: 'en' },
      React.createElement(ThreadComposer, {
        draft: '',
        isSending: false,
        sendError: null,
        sendBlockedReason: null,
        isPolling: false,
        sendDisabled: false,
        attachments: [],
        isUploadingAttachment: false,
        submitLabel: 'Send',
        onComposerOptionsChange: () => {},
        onDraftChange: () => {},
        onAddAttachments: () => {},
        onRemoveAttachment: () => {},
        onSend: () => {}
      })
    )
  )
);
assert.ok(enComposerHtml.includes('Continue typing…'), '英文 ThreadComposer 应显示 Continue typing…');
assert.ok(enComposerHtml.includes('Default mode'), '英文 ThreadComposer 应显示 Default mode');
assert.ok(enComposerHtml.includes('Approval: Default'), '英文 ThreadComposer 应显示 Approval: Default');
assert.ok(!enComposerHtml.includes('继续输入消息…'), '英文 ThreadComposer 不应包含 继续输入消息…');
assert.ok(!enComposerHtml.includes('默认模式'), '英文 ThreadComposer 不应包含 默认模式');
assert.ok(!enComposerHtml.includes('权限: 默认'), '英文 ThreadComposer 不应包含 权限: 默认');

// 4. 英文渲染 GitStatusSheetBody
const enGitHtml = renderToStaticMarkup(
  React.createElement(
    RemoteProvider,
    null,
    React.createElement(
      LanguageProvider,
      { lang: 'en' },
      React.createElement(GitStatusSheetBody, {
        threadID: 'thread-1',
        onClose: () => {}
      })
    )
  )
);
assert.ok(enGitHtml.includes('Workspace Status'), '英文 GitStatusSheetBody 应显示 Workspace Status');
assert.ok(enGitHtml.includes('Branches'), '英文 GitStatusSheetBody 应显示 Branches');
assert.ok(enGitHtml.includes('Refresh'), '英文 GitStatusSheetBody 应显示 Refresh');
assert.ok(enGitHtml.includes('Close'), '英文 GitStatusSheetBody 应显示 Close');
assert.ok(!enGitHtml.includes('工作区状态'), '英文 GitStatusSheetBody 不应包含 工作区状态');
assert.ok(!enGitHtml.includes('分支列表'), '英文 GitStatusSheetBody 不应包含 分支列表');

// 5. 英文渲染 ThreadView
const sampleThread: RemoteThreadSummary = {
  id: 'thread-1',
  projectID: 'proj-1',
  title: 'Test chat',
  provider: 'magpie',
  model: 'magpie-default',
  effort: null,
  isRunning: false,
  isArchived: false,
  isPinned: false,
  isDormant: false,
  hasUnread: false,
  attention: '',
  lastActivityText: null,
  section: '',
  orderKey: '',
  updatedAt: '2026-12-03T00:00:00Z',
  lastStatus: null,
  hasPendingRequest: false,
  taskID: null,
  goalID: null,
  runtimeMode: 'supervised',
  interactionMode: 'build',
  fastMode: false,
  worktreeRequested: false,
  swarmEnabled: false,
  swarmPairID: null,
  swarmBeesProvider: null,
  swarmBeesModel: null,
  swarmBeesEffort: null
};
const enThreadViewHtml = renderToStaticMarkup(
  React.createElement(
    RemoteProvider,
    null,
    React.createElement(
      LanguageProvider,
      { lang: 'en' },
      React.createElement(ThreadView, {
        thread: sampleThread
      })
    )
  )
);
assert.ok(
  enThreadViewHtml.includes('Loading chat history...'),
  '英文 ThreadView 应显示 Loading chat history...'
);
assert.ok(!enThreadViewHtml.includes('正在加载会话历史'), '英文 ThreadView 不应包含 正在加载会话历史');

// 6. 英文复数函数校验（n = 1 与 n = 2）
assert.equal(kanbanMessages.en.waitingItems(1), 'Waiting on 1 item');
assert.equal(kanbanMessages.en.waitingItems(2), 'Waiting on 2 items');
assert.equal(threadListMessages.en.openDecisionsAria(1), '1 open decision');
assert.equal(threadListMessages.en.openDecisionsAria(2), '2 open decisions');
assert.equal(composerMessages.en.tierOverrideCount(1), '1 tier override');
assert.equal(composerMessages.en.tierOverrideCount(2), '2 tier overrides');
assert.equal(
  threadViewMessages.en.attachmentLimitError(1),
  'You can add up to 1 attachment per message'
);
assert.equal(
  threadViewMessages.en.attachmentLimitError(2),
  'You can add up to 2 attachments per message'
);
assert.equal(gitMessages.en.aheadCount(1), 'Ahead 1');
assert.equal(gitMessages.en.aheadCount(2), 'Ahead 2');
