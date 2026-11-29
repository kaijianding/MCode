import {
  activeFilterCount,
  filterPRs,
  prFilterOptions
} from './prFilters';
import type { RemoteGitPRSummary } from '../context/remoteGitApi';

function assertEqual(actual: unknown, expected: unknown, message: string): void {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) {
    throw new Error(`${message}：期望 ${JSON.stringify(expected)}，实际 ${JSON.stringify(actual)}`);
  }
}

const sampleItems: RemoteGitPRSummary[] = [
  {
    number: 418,
    title: 'PR 窗口支持按身份默认视图',
    state: 'open',
    isDraft: false,
    author: 'liukai',
    headBranch: 'feat/pr-filter-views',
    baseBranch: 'main',
    labels: ['ui', 'enhancement']
  },
  {
    number: 415,
    title: '修复 Windows 高 DPI 缩放下 PR 浮层偏移',
    state: 'open',
    isDraft: false,
    author: 'alice',
    headBranch: 'fix/win-dpi-popover',
    baseBranch: 'main',
    labels: ['bug', 'windows']
  },
  {
    number: 412,
    title: '草稿：重构侧栏会话列表滚动',
    state: 'open',
    isDraft: true,
    author: 'bob',
    headBranch: 'perf/sidebar-virtual',
    baseBranch: 'release/v2',
    labels: ['performance', 'ui']
  },
  {
    number: 409,
    title: '补充 MCP 断连自动重连策略',
    state: 'open',
    isDraft: false,
    author: 'alice',
    headBranch: 'fix/mcp-reconnect',
    baseBranch: 'release/v2'
  }
];

// 1. filterPRs：空条件返回全部
assertEqual(
  filterPRs(sampleItems, {}).map((item) => item.number),
  [418, 415, 412, 409],
  '空条件应返回全部条目'
);

// 2. filterPRs：标题不区分大小写搜索，以及 #编号 匹配
assertEqual(
  filterPRs(sampleItems, { query: '  dpi ' }).map((item) => item.number),
  [415],
  'query 应按标题不区分大小写匹配'
);
assertEqual(
  filterPRs(sampleItems, { query: '#418' }).map((item) => item.number),
  [418],
  'query 应支持 #编号 匹配'
);
assertEqual(
  filterPRs(sampleItems, { query: '412' }).map((item) => item.number),
  [412],
  'query 应支持纯编号匹配'
);

// 3. filterPRs：作者、标签、目标分支、隐藏草稿与组合过滤
assertEqual(
  filterPRs(sampleItems, { author: 'alice', base: 'release/v2' }).map((item) => item.number),
  [409],
  '作者与目标分支组合过滤'
);
assertEqual(
  filterPRs(sampleItems, { label: 'ui', hideDraft: true }).map((item) => item.number),
  [418],
  '标签与隐藏草稿组合过滤'
);
assertEqual(
  filterPRs(sampleItems, {
    query: 'PR',
    author: 'liukai',
    label: 'enhancement',
    base: 'main',
    hideDraft: true
  }).map((item) => item.number),
  [418],
  '全部条件组合过滤'
);

// 4. prFilterOptions：去重与排序
assertEqual(
  prFilterOptions(sampleItems),
  {
    authors: ['alice', 'bob', 'liukai'],
    labels: ['bug', 'enhancement', 'performance', 'ui', 'windows'],
    bases: ['main', 'release/v2']
  },
  'prFilterOptions 应去重并排序'
);
assertEqual(
  prFilterOptions([
    {
      number: 1,
      title: '空字段处理',
      state: 'open',
      isDraft: false,
      author: '',
      headBranch: 'a',
      baseBranch: '',
      labels: ['', 'bug']
    }
  ]),
  {
    authors: [],
    labels: ['bug'],
    bases: []
  },
  'prFilterOptions 应忽略空字符串'
);

// 5. activeFilterCount：默认 0，state 非 open 与各本地条件各计 1
assertEqual(
  activeFilterCount({ author: '', label: '', base: '', hideDraft: false }, 'open'),
  0,
  '无筛选且 state=open 时应为 0'
);
assertEqual(
  activeFilterCount({ author: '', label: '', base: '', hideDraft: false }, 'merged'),
  1,
  'state=merged 应计 1 项'
);
assertEqual(
  activeFilterCount({ author: 'alice', label: '', base: 'main', hideDraft: true }, 'closed'),
  4,
  'state=closed 加作者、目标分支和隐藏草稿应计 4 项'
);
assertEqual(
  activeFilterCount({ author: 'alice', label: 'bug', base: 'main', hideDraft: true }, 'merged'),
  5,
  '全部筛选项开启时应计 5 项'
);
