// PR 列表本地过滤与选项提取纯函数

import type { RemoteGitPRState, RemoteGitPRSummary } from '../context/remoteGitApi';

export interface PRLocalFilters {
  author: string;
  label: string;
  base: string;
  hideDraft: boolean;
}

export interface PRFilterCriteria extends PRLocalFilters {
  query: string;
}

export interface PRFilterOptions {
  authors: string[];
  labels: string[];
  bases: string[];
}

export const EMPTY_PR_LOCAL_FILTERS: PRLocalFilters = {
  author: '',
  label: '',
  base: '',
  hideDraft: false
};

function compareText(a: string, b: string): number {
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

/** 按搜索词（标题与 #编号，不区分大小写）、作者、标签、目标分支与草稿状态过滤 PR 列表。 */
export function filterPRs(
  items: readonly RemoteGitPRSummary[],
  criteria: Partial<PRFilterCriteria>
): RemoteGitPRSummary[] {
  const normalizedQuery = (criteria.query ?? '').trim().toLowerCase();
  const author = criteria.author ?? '';
  const label = criteria.label ?? '';
  const base = criteria.base ?? '';
  const hideDraft = Boolean(criteria.hideDraft);

  return items.filter((item) => {
    if (author && item.author !== author) return false;
    if (label && !(item.labels ?? []).includes(label)) return false;
    if (base && item.baseBranch !== base) return false;
    if (hideDraft && item.isDraft) return false;
    if (normalizedQuery) {
      const titleMatch = item.title.toLowerCase().includes(normalizedQuery);
      const numberMatch = `#${item.number}`.toLowerCase().includes(normalizedQuery);
      if (!titleMatch && !numberMatch) return false;
    }
    return true;
  });
}

/** 从列表条目提取去重并排序后的作者、标签与目标分支选项。 */
export function prFilterOptions(items: readonly RemoteGitPRSummary[]): PRFilterOptions {
  const authorSet = new Set<string>();
  const labelSet = new Set<string>();
  const baseSet = new Set<string>();

  for (const item of items) {
    if (item.author) authorSet.add(item.author);
    if (item.baseBranch) baseSet.add(item.baseBranch);
    for (const label of item.labels ?? []) {
      if (label) labelSet.add(label);
    }
  }

  return {
    authors: Array.from(authorSet).sort(compareText),
    labels: Array.from(labelSet).sort(compareText),
    bases: Array.from(baseSet).sort(compareText)
  };
}

/** 计算生效的筛选数量：state 非 open 计 1，作者/标签/目标分支非空与 hideDraft 各计 1。 */
export function activeFilterCount(
  filters: Partial<PRLocalFilters>,
  state: RemoteGitPRState = 'open'
): number {
  let count = 0;
  if (state !== 'open') count += 1;
  if (filters.author) count += 1;
  if (filters.label) count += 1;
  if (filters.base) count += 1;
  if (filters.hideDraft) count += 1;
  return count;
}
