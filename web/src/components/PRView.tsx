// 顶层 PR 视图：宽屏左栏列表 + 右栏详情，窄屏（<768px）列表与详情栈式切换并带返回按钮。

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useRemote } from '../context/RemoteContext';
import {
  GIT_EXT_METHODS,
  fetchGitPRDetail,
  fetchGitPRList,
  startGitPRReview,
  type FetchGitPRListOptions,
  type RemoteGitPRDetail,
  type RemoteGitPRState,
  type RemoteGitPRSummary,
  type RemoteGitPRView
} from '../context/remoteGitApi';
import { useRemoteCall } from '../context/useRemoteCall';
import { moveTargetProjects } from '../utils/builtinProjects';
import { GitPRDetailView, GitPRListRow } from './GitPRPanel';
import {
  ArrowPathIcon,
  ExclamationTriangleIcon,
  FunnelIcon,
  GitPullRequestIcon,
  SearchIcon,
  XMarkIcon
} from './Icons';
import {
  EMPTY_PR_LOCAL_FILTERS,
  activeFilterCount,
  filterPRs,
  prFilterOptions,
  type PRLocalFilters
} from './prFilters';
import { SheetFrame } from './sheet/SheetFrame';

const PR_WIDE_QUERY = '(min-width: 768px)';

const PR_VIEW_OPTIONS: ReadonlyArray<{ id: RemoteGitPRView; label: string }> = [
  { id: 'mine', label: '我创建的' },
  { id: 'review', label: '待我评审' },
  { id: 'all', label: '全部开放' }
];

const PR_STATE_OPTIONS: ReadonlyArray<{ id: RemoteGitPRState; label: string }> = [
  { id: 'open', label: '开放' },
  { id: 'merged', label: '已合并' },
  { id: 'closed', label: '已关闭' }
];

function readIsWidePR(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false;
  return window.matchMedia(PR_WIDE_QUERY).matches;
}

function useIsWidePR(): boolean {
  const [wide, setWide] = useState(readIsWidePR);
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const query = window.matchMedia(PR_WIDE_QUERY);
    const handleChange = (event: MediaQueryListEvent) => setWide(event.matches);
    setWide(query.matches);
    query.addEventListener('change', handleChange);
    return () => query.removeEventListener('change', handleChange);
  }, []);
  return wide;
}

export interface PRViewProps {
  initialNumber?: number | null;
  onSelectPR?: (number: number | null, options?: { replace?: boolean }) => void;
  onOpenThread?: (threadID: string, message?: string) => void;
}

interface FilterOptionGroupProps {
  label: string;
  options: readonly string[];
  value: string;
  onChange: (next: string) => void;
}

const FilterOptionGroup: React.FC<FilterOptionGroupProps> = ({ label, options, value, onChange }) => (
  <div className="space-y-2">
    <div className="text-mc-caption font-semibold text-mc-text-tertiary">{label}</div>
    <div role="radiogroup" aria-label={label} className="flex flex-wrap gap-2">
      <button
        type="button"
        role="radio"
        aria-checked={value === ''}
        onClick={() => onChange('')}
        className={`filter-chip touch-hit-44 transition-colors duration-[var(--mc-dur-fast)] motion-reduce:transition-none ${
          value === '' ? 'filter-chip--active' : ''
        }`}
      >
        <span>全部</span>
      </button>
      {options.map((option) => {
        const selected = value === option;
        return (
          <button
            key={option}
            type="button"
            role="radio"
            aria-checked={selected}
            onClick={() => onChange(selected ? '' : option)}
            className={`filter-chip touch-hit-44 max-w-full transition-colors duration-[var(--mc-dur-fast)] motion-reduce:transition-none ${
              selected ? 'filter-chip--active' : ''
            }`}
          >
            <span className="truncate">{option}</span>
          </button>
        );
      })}
    </div>
  </div>
);

export const PRView: React.FC<PRViewProps> = ({ initialNumber = null, onSelectPR, onOpenThread }) => {
  const { projects, selectedProjectID, threads, currentThread, connectionState, loadThreads } = useRemote();
  const { call, supportsMethod } = useRemoteCall();
  const isWide = useIsWidePR();

  const canPR = supportsMethod('git.pr.list');
  const canPRDetail = supportsMethod('git.pr.detail');
  const canStartReview = supportsMethod(GIT_EXT_METHODS.prStartReview);

  const availableProjects = useMemo(() => {
    const regular = moveTargetProjects(projects);
    return regular.length > 0 ? regular : projects;
  }, [projects]);

  const [fallbackProjectID, setFallbackProjectID] = useState<string | null>(null);
  const effectiveProjectID = useMemo(() => {
    if (selectedProjectID) return selectedProjectID;
    if (fallbackProjectID && availableProjects.some((p) => p.id === fallbackProjectID)) {
      return fallbackProjectID;
    }
    const withThreads = availableProjects.find((p) =>
      threads.some((t) => t.projectID === p.id)
    );
    return (withThreads ?? availableProjects[0])?.id ?? null;
  }, [availableProjects, fallbackProjectID, selectedProjectID, threads]);

  const targetThreadID = useMemo(() => {
    if (!effectiveProjectID) return null;
    if (currentThread && currentThread.projectID === effectiveProjectID) {
      return currentThread.id;
    }
    const active = threads.find((t) => t.projectID === effectiveProjectID && !t.isArchived);
    return (active ?? threads.find((t) => t.projectID === effectiveProjectID))?.id ?? null;
  }, [currentThread, effectiveProjectID, threads]);

  const [items, setItems] = useState<RemoteGitPRSummary[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [selectedNumber, setSelectedNumber] = useState<number | null>(() => initialNumber ?? null);
  const [details, setDetails] = useState<Record<number, RemoteGitPRDetail>>({});
  const [detailLoading, setDetailLoading] = useState<number | null>(null);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [startingReviewNumber, setStartingReviewNumber] = useState<number | null>(null);
  const [reviewError, setReviewError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  // requestedView 未指定时由服务端按账号角色返回默认视图（resolvedView）
  const [requestedView, setRequestedView] = useState<RemoteGitPRView | undefined>(undefined);
  const [resolvedView, setResolvedView] = useState<RemoteGitPRView | null>(null);
  const [prState, setPrState] = useState<RemoteGitPRState>('open');
  const [stateExplicit, setStateExplicit] = useState(false);
  const [query, setQuery] = useState('');
  const [filters, setFilters] = useState<PRLocalFilters>(EMPTY_PR_LOCAL_FILTERS);
  const [filterOpen, setFilterOpen] = useState(false);

  const activeView = requestedView ?? resolvedView;

  const reqIdRef = useRef(0);
  const detailReqIdRef = useRef(0);
  const reviewReqIdRef = useRef(0);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      reqIdRef.current += 1;
      detailReqIdRef.current += 1;
      reviewReqIdRef.current += 1;
    };
  }, []);

  useEffect(() => {
    setSelectedNumber(initialNumber ?? null);
  }, [initialNumber]);

  // 切换项目时重置视图、筛选与选中态
  const prevProjectRef = useRef(effectiveProjectID);
  useEffect(() => {
    if (prevProjectRef.current === effectiveProjectID) return;
    prevProjectRef.current = effectiveProjectID;
    setRequestedView(undefined);
    setResolvedView(null);
    setPrState('open');
    setStateExplicit(false);
    setQuery('');
    setFilters(EMPTY_PR_LOCAL_FILTERS);
    setFilterOpen(false);
    setSelectedNumber(null);
    setDetails({});
    setDetailError(null);
    setReviewError(null);
    onSelectPR?.(null, { replace: true });
  }, [effectiveProjectID, onSelectPR]);

  useEffect(() => {
    if (!canPR || connectionState !== 'connected' || !targetThreadID) {
      setLoading(false);
      setLoadError(null);
      if (!targetThreadID) setItems([]);
      return;
    }

    const reqId = ++reqIdRef.current;
    setLoading(true);
    setLoadError(null);

    const listOpts: FetchGitPRListOptions = {};
    if (requestedView) listOpts.view = requestedView;
    if (stateExplicit || requestedView) listOpts.state = prState;

    void fetchGitPRList(call, targetThreadID, listOpts)
      .then((result) => {
        if (!mountedRef.current || reqId !== reqIdRef.current) return;
        setResolvedView(result.view);
        setItems(result.items);
        setDetails({});
        setDetailError(null);
      })
      .catch((err: unknown) => {
        if (!mountedRef.current || reqId !== reqIdRef.current) return;
        setItems([]);
        setDetails({});
        setLoadError(err instanceof Error ? err.message : '读取 PR/MR 列表失败');
      })
      .finally(() => {
        if (mountedRef.current && reqId === reqIdRef.current) {
          setLoading(false);
        }
      });
  }, [call, canPR, connectionState, prState, reloadToken, requestedView, stateExplicit, targetThreadID]);

  const filterOptions = useMemo(() => prFilterOptions(items), [items]);
  const filteredItems = useMemo(
    () => filterPRs(items, { query, ...filters }),
    [filters, items, query]
  );
  const filterCount = useMemo(() => activeFilterCount(filters, prState), [filters, prState]);
  const hasAnyFilterOrQuery = query.trim() !== '' || filterCount > 0;

  // 宽屏下默认选中第一条符合条件的 PR，方便右侧直接展示详情
  useEffect(() => {
    if (!isWide || filteredItems.length === 0) return;
    if (selectedNumber !== null && filteredItems.some((item) => item.number === selectedNumber)) {
      return;
    }
    setSelectedNumber(filteredItems[0].number);
  }, [filteredItems, isWide, selectedNumber]);

  const loadDetail = useCallback(
    async (prNumber: number) => {
      if (!targetThreadID || !canPRDetail || connectionState !== 'connected') return;
      const reqId = ++detailReqIdRef.current;
      setDetailError(null);
      setDetailLoading(prNumber);
      try {
        const detail = await fetchGitPRDetail(call, targetThreadID, prNumber);
        if (!mountedRef.current || reqId !== detailReqIdRef.current) return;
        setDetails((prev) => ({ ...prev, [prNumber]: detail }));
      } catch (err: unknown) {
        if (!mountedRef.current || reqId !== detailReqIdRef.current) return;
        setDetailError(err instanceof Error ? err.message : '读取 PR/MR 详情失败');
      } finally {
        if (mountedRef.current && reqId === detailReqIdRef.current) {
          setDetailLoading((prev) => (prev === prNumber ? null : prev));
        }
      }
    },
    [call, canPRDetail, connectionState, targetThreadID]
  );

  useEffect(() => {
    if (selectedNumber === null || !targetThreadID || !canPRDetail || connectionState !== 'connected') {
      return;
    }
    if (details[selectedNumber]) return;
    void loadDetail(selectedNumber);
  }, [canPRDetail, connectionState, details, loadDetail, selectedNumber, targetThreadID]);

  const handleSelectView = useCallback(
    (nextView: RemoteGitPRView) => {
      if (nextView === activeView && requestedView !== undefined) return;
      setRequestedView(nextView);
    },
    [activeView, requestedView]
  );

  const handleChangeState = useCallback(
    (nextState: RemoteGitPRState) => {
      if (nextState === prState) return;
      if (requestedView === undefined && resolvedView) {
        setRequestedView(resolvedView);
      }
      setStateExplicit(true);
      setPrState(nextState);
    },
    [prState, requestedView, resolvedView]
  );

  const handleClearSecondaryFilters = useCallback(() => {
    setFilters(EMPTY_PR_LOCAL_FILTERS);
    if (prState !== 'open') {
      if (requestedView === undefined && resolvedView) {
        setRequestedView(resolvedView);
      }
      setStateExplicit(true);
      setPrState('open');
    }
  }, [prState, requestedView, resolvedView]);

  const handleClearAllFilters = useCallback(() => {
    setQuery('');
    handleClearSecondaryFilters();
  }, [handleClearSecondaryFilters]);

  const handleSelectItem = useCallback(
    (item: RemoteGitPRSummary) => {
      setDetailError(null);
      setReviewError(null);
      setSelectedNumber(item.number);
      onSelectPR?.(item.number, { replace: isWide });
    },
    [isWide, onSelectPR]
  );

  const handleBack = useCallback(() => {
    setSelectedNumber(null);
    setDetailError(null);
    setReviewError(null);
    onSelectPR?.(null, { replace: true });
  }, [onSelectPR]);

  const handleStartReview = useCallback(async () => {
    if (selectedNumber === null || !targetThreadID || !canStartReview || connectionState !== 'connected') {
      return;
    }
    const prNumber = selectedNumber;
    const reqId = ++reviewReqIdRef.current;
    setReviewError(null);
    setStartingReviewNumber(prNumber);
    try {
      const result = await startGitPRReview(call, targetThreadID, prNumber);
      if (!mountedRef.current || reqId !== reviewReqIdRef.current) return;
      void loadThreads(effectiveProjectID);
      if (onOpenThread) {
        onOpenThread(result.threadID, result.message);
      } else if (typeof window !== 'undefined') {
        window.location.hash = `#/t/${encodeURIComponent(result.threadID)}`;
      }
    } catch (err: unknown) {
      if (!mountedRef.current || reqId !== reviewReqIdRef.current) return;
      setReviewError(err instanceof Error ? err.message : '发起 AI 审查失败');
    } finally {
      if (mountedRef.current && reqId === reviewReqIdRef.current) {
        setStartingReviewNumber((prev) => (prev === prNumber ? null : prev));
      }
    }
  }, [
    call,
    canStartReview,
    connectionState,
    effectiveProjectID,
    loadThreads,
    onOpenThread,
    selectedNumber,
    targetThreadID
  ]);

  const selectedSummary =
    selectedNumber !== null ? items.find((item) => item.number === selectedNumber) ?? null : null;
  const activeDetail = selectedNumber !== null ? details[selectedNumber] ?? null : null;

  if (!canPR) {
    return (
      <div className="empty-state">
        <div className="empty-state__icon">
          <GitPullRequestIcon className="h-6 w-6" aria-hidden="true" />
        </div>
        <h2>当前 Mac 暂不支持 PR 查看</h2>
      </div>
    );
  }

  const projectSwitcher =
    selectedProjectID === null && availableProjects.length > 1 ? (
      <div className="filter-row !mt-0 px-3 py-2 border-b border-mc-hairline" role="toolbar" aria-label="选择项目查看 PR">
        {availableProjects.map((project) => {
          const selected = effectiveProjectID === project.id;
          return (
            <button
              key={project.id}
              type="button"
              className={`filter-chip touch-hit-44 ${selected ? 'filter-chip--active' : ''}`}
              aria-pressed={selected}
              onClick={() => setFallbackProjectID(project.id)}
            >
              <span>{project.name}</span>
            </button>
          );
        })}
      </div>
    ) : null;

  const listPane = (
    <div className="flex flex-col min-h-0 flex-1 overflow-hidden">
      {projectSwitcher}
      <div className="flex items-center justify-between gap-2 px-3 py-2 border-b border-mc-hairline shrink-0">
        <span className="text-mc-footnote text-mc-text-secondary">
          {loading ? '正在读取...' : `共 ${filteredItems.length} 条`}
        </span>
        <button
          type="button"
          onClick={() => setReloadToken((prev) => prev + 1)}
          disabled={loading || !targetThreadID || connectionState !== 'connected'}
          aria-label="刷新 PR 列表"
          title="刷新"
          className="inline-flex items-center justify-center w-11 h-11 rounded-lg text-mc-text-secondary hover:bg-mc-overlay-hover hover:text-mc-text-primary active:bg-mc-overlay-pressed disabled:opacity-40 transition-colors motion-reduce:transition-none"
        >
          <ArrowPathIcon className="w-4 h-4" />
        </button>
      </div>

      <div className="px-3 py-2 border-b border-mc-hairline space-y-2 shrink-0">
        <div className="view-switch w-full" role="tablist" aria-label="PR 视图">
          {PR_VIEW_OPTIONS.map((option) => {
            const selected = activeView === option.id;
            return (
              <button
                key={option.id}
                type="button"
                role="tab"
                aria-selected={selected}
                onClick={() => handleSelectView(option.id)}
                className={`view-switch__item flex-1 justify-center min-w-0 touch-hit-44 transition-colors duration-[var(--mc-dur-snap)] motion-reduce:transition-none ${
                  selected ? 'view-switch__item--active' : ''
                }`}
              >
                <span className="truncate">{option.label}</span>
              </button>
            );
          })}
        </div>

        <div className="flex items-center gap-2 min-w-0">
          <div className="search-field flex-1 min-w-0">
            <SearchIcon className="h-4 w-4 shrink-0 text-mc-text-secondary" aria-hidden="true" />
            <input
              type="search"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Escape' && query) {
                  setQuery('');
                }
              }}
              placeholder="搜索标题或 #编号"
              aria-label="搜索 PR"
              className="text-base sm:text-sm"
              enterKeyHint="search"
              autoComplete="off"
            />
            {query && (
              <button
                type="button"
                className="search-field__clear touch-hit-44"
                aria-label="清除搜索"
                onClick={() => setQuery('')}
              >
                <XMarkIcon className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          <div className="flex items-center gap-1 shrink-0">
            <button
              type="button"
              onClick={() => setFilterOpen(true)}
              aria-expanded={filterOpen}
              aria-haspopup="dialog"
              className={`inline-flex items-center justify-center gap-1.5 min-h-[42px] px-3 rounded-[11px] border text-mc-footnote font-semibold transition-colors duration-[var(--mc-dur-snap)] motion-reduce:transition-none shrink-0 ${
                filterCount > 0
                  ? 'border-[color-mix(in_srgb,var(--primary)_35%,var(--border))] bg-[color-mix(in_srgb,var(--primary)_11%,transparent)] text-[var(--primary)]'
                  : 'border-[var(--border)] bg-[var(--card)] text-[var(--foreground-muted)] hover:bg-mc-overlay-hover hover:text-[var(--foreground)]'
              }`}
            >
              <FunnelIcon className="w-4 h-4 shrink-0" aria-hidden="true" />
              <span>筛选</span>
              {filterCount > 0 && (
                <span className="inline-flex items-center justify-center min-w-[18px] h-[18px] px-1 rounded-full bg-[var(--primary)] text-white text-[11px] font-semibold leading-none">
                  {filterCount}
                </span>
              )}
            </button>
            {filterCount > 0 && (
              <button
                type="button"
                onClick={handleClearSecondaryFilters}
                aria-label="清除筛选"
                title="清除筛选"
                className="inline-flex items-center justify-center min-w-[36px] min-h-[42px] touch-hit-44 rounded-[11px] border border-[var(--border)] bg-[var(--card)] text-mc-text-secondary hover:bg-mc-overlay-hover hover:text-mc-text-primary transition-colors duration-[var(--mc-dur-snap)] motion-reduce:transition-none shrink-0"
              >
                <XMarkIcon className="w-3.5 w-3.5" />
              </button>
            )}
          </div>
        </div>
      </div>

      <div className="flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-contain p-2 space-y-1">
        {loadError && (
          <div className="inline-alert inline-alert--danger" role="alert">
            <div className="flex items-start gap-2 min-w-0 flex-1">
              <ExclamationTriangleIcon className="w-4 h-4 shrink-0 mt-0.5 text-mc-danger" />
              <span className="break-words select-text">{loadError}</span>
            </div>
            <button
              type="button"
              onClick={() => setReloadToken((prev) => prev + 1)}
              disabled={loading}
              className="inline-alert__action min-h-[44px] px-2 flex items-center"
            >
              重试
            </button>
          </div>
        )}

        {!targetThreadID ? (
          <div className="empty-state">
            <div className="empty-state__icon">
              <GitPullRequestIcon className="h-6 w-6" aria-hidden="true" />
            </div>
            <h2>暂无可用会话</h2>
          </div>
        ) : loading && items.length === 0 ? (
          <div className="empty-state">
            <span className="loading-spinner mb-1" />
            <h2>正在读取 PR/MR</h2>
          </div>
        ) : !loadError && filteredItems.length === 0 ? (
          hasAnyFilterOrQuery ? (
            <div className="empty-state">
              <p className="text-mc-body text-mc-text-secondary">没有符合筛选条件的 PR/MR</p>
              <button
                type="button"
                onClick={handleClearAllFilters}
                className="primary-button touch-hit-44"
              >
                清除筛选
              </button>
            </div>
          ) : activeView === 'review' ? (
            <div className="empty-state">
              <p className="text-mc-body text-mc-text-secondary">没有待你评审的 PR/MR</p>
            </div>
          ) : (
            <div className="empty-state">
              <h2>没有开放的 PR/MR</h2>
            </div>
          )
        ) : (
          <ul className="space-y-1">
            {filteredItems.map((item) => (
              <li key={item.number}>
                <GitPRListRow
                  item={item}
                  selected={isWide && item.number === selectedNumber}
                  onSelect={handleSelectItem}
                />
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );

  const filterSheet = filterOpen ? (
    <SheetFrame
      onRequestClose={() => setFilterOpen(false)}
      size="panel"
      labelledBy="pr-filter-sheet-title"
    >
      <div className="sheet-handle shrink-0" aria-hidden="true" />
      <div className="flex items-center justify-between gap-2 pb-3 border-b border-mc-hairline shrink-0">
        <h2 id="pr-filter-sheet-title" className="text-mc-title font-semibold text-mc-text-primary">
          筛选条件
        </h2>
        <div className="flex items-center gap-1 shrink-0">
          <button
            type="button"
            onClick={handleClearSecondaryFilters}
            disabled={filterCount === 0}
            className="min-h-[44px] px-2.5 rounded-lg text-mc-footnote font-medium text-mc-text-secondary hover:bg-mc-overlay-hover hover:text-mc-text-primary disabled:opacity-40 transition-colors motion-reduce:transition-none"
          >
            清除筛选
          </button>
          <button
            type="button"
            onClick={() => setFilterOpen(false)}
            aria-label="关闭筛选"
            className="icon-button"
          >
            <XMarkIcon className="w-4 h-4" />
          </button>
        </div>
      </div>

      <div className="flex-1 min-h-0 overflow-y-auto overflow-x-hidden py-4 space-y-5">
        <div className="space-y-2">
          <div className="text-mc-caption font-semibold text-mc-text-tertiary">状态</div>
          <div role="radiogroup" aria-label="状态" className="flex flex-wrap gap-2">
            {PR_STATE_OPTIONS.map((option) => {
              const selected = prState === option.id;
              return (
                <button
                  key={option.id}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  onClick={() => handleChangeState(option.id)}
                  className={`filter-chip touch-hit-44 transition-colors duration-[var(--mc-dur-fast)] motion-reduce:transition-none ${
                    selected ? 'filter-chip--active' : ''
                  }`}
                >
                  <span>{option.label}</span>
                </button>
              );
            })}
          </div>
        </div>

        <FilterOptionGroup
          label="作者"
          options={filterOptions.authors}
          value={filters.author}
          onChange={(author) => setFilters((prev) => ({ ...prev, author }))}
        />

        <FilterOptionGroup
          label="标签"
          options={filterOptions.labels}
          value={filters.label}
          onChange={(label) => setFilters((prev) => ({ ...prev, label }))}
        />

        <FilterOptionGroup
          label="目标分支"
          options={filterOptions.bases}
          value={filters.base}
          onChange={(base) => setFilters((prev) => ({ ...prev, base }))}
        />

        <div className="pt-2 border-t border-mc-hairline">
          <button
            type="button"
            role="switch"
            aria-checked={filters.hideDraft}
            onClick={() => setFilters((prev) => ({ ...prev, hideDraft: !prev.hideDraft }))}
            className="w-full min-h-[44px] flex items-center justify-between gap-3 px-1 rounded-lg text-left hover:bg-mc-overlay-hover transition-colors motion-reduce:transition-none"
          >
            <span className="text-mc-body font-medium text-mc-text-primary">隐藏草稿</span>
            <span
              className={`settings-switch motion-reduce:transition-none${filters.hideDraft ? ' is-on' : ''}`}
              aria-hidden="true"
            >
              <span className="settings-switch-knob motion-reduce:transition-none" />
            </span>
          </button>
        </div>
      </div>

      <div className="pt-3 border-t border-mc-hairline shrink-0">
        <button
          type="button"
          onClick={() => setFilterOpen(false)}
          className="primary-button primary-button--wide touch-hit-44"
        >
          完成
        </button>
      </div>
    </SheetFrame>
  ) : null;

  if (isWide) {
    return (
      <>
        <div className="flex flex-1 min-h-0 overflow-hidden bg-screen">
          <aside className="w-[320px] lg:w-[360px] shrink-0 border-r border-mc-hairline flex flex-col min-h-0 bg-mc-surface-main">
            {listPane}
          </aside>
          <section className="flex-1 min-w-0 min-h-0 overflow-y-auto overflow-x-hidden overscroll-contain px-6 py-5">
            {selectedNumber !== null ? (
              <div className="max-w-3xl">
                <GitPRDetailView
                  number={selectedNumber}
                  summary={selectedSummary}
                  detail={activeDetail}
                  loading={detailLoading === selectedNumber}
                  error={detailError}
                  onRetry={() => void loadDetail(selectedNumber)}
                  canStartReview={canStartReview}
                  startingReview={startingReviewNumber === selectedNumber}
                  reviewDisabled={!targetThreadID || connectionState !== 'connected'}
                  reviewError={reviewError}
                  onStartReview={() => void handleStartReview()}
                />
              </div>
            ) : (
              <div className="empty-state h-full">
                <div className="empty-state__icon">
                  <GitPullRequestIcon className="h-6 w-6" aria-hidden="true" />
                </div>
                <h2>{filteredItems.length > 0 ? '选择左侧 PR 查看详情' : '没有开放的 PR/MR'}</h2>
              </div>
            )}
          </section>
        </div>
        {filterSheet}
      </>
    );
  }

  if (selectedNumber !== null) {
    return (
      <>
        <div className="flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-contain px-4 py-3 pb-[calc(20px+var(--sab))]">
          <GitPRDetailView
            number={selectedNumber}
            summary={selectedSummary}
            detail={activeDetail}
            loading={detailLoading === selectedNumber}
            error={detailError}
            onRetry={() => void loadDetail(selectedNumber)}
            onBack={handleBack}
            canStartReview={canStartReview}
            startingReview={startingReviewNumber === selectedNumber}
            reviewDisabled={!targetThreadID || connectionState !== 'connected'}
            reviewError={reviewError}
            onStartReview={() => void handleStartReview()}
          />
        </div>
        {filterSheet}
      </>
    );
  }

  return (
    <>
      <div key="pr-list" className="pr-view-enter flex flex-1 min-h-0 flex-col overflow-hidden">
        {listPane}
      </div>
      {filterSheet}
    </>
  );
};
