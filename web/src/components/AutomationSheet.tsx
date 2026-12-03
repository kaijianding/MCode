import { SheetFrame } from './sheet/SheetFrame';
// 自动化运行记录面板：一级为当前项目的自动化列表，点进去看某个自动化的运行记录。
// 数据来自宿主扩展方法 automations.*（internal/remote/automation_ext_methods.go）。
// 除查看、立即运行、标记已读与归档外，宿主声明写方法时还支持新建、编辑、暂停/恢复、重置、删除。

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useMessages } from '../i18n/LanguageProvider';
import { automationMessages } from '../i18n/messages/automation';
import { commonMessages } from '../i18n/messages/common';
import {
  useAutomationRuns,
  useProjectAutomations,
  useRemoteAutomationApi,
  type RemoteAutomationExtAutomation,
  type RemoteAutomationExtInput,
  type RemoteAutomationExtRun
} from '../context/remoteAutomationApi';
import { useRemoteStatic } from '../context/RemoteContext';
import { pickableProjects } from '../utils/builtinProjects';
import { formatRelativeTime } from '../utils/date';
import { automationRunStatusInfo, isStewardOrigin } from '../utils/taskStatus';
import {
  filterAutomations,
  type AutomationOriginFilter,
  type AutomationStatusFilter
} from '../utils/taskFilter';
import { AutomationEditForm } from './AutomationEditForm';
import { ConfirmDialog } from './ConfirmDialog';
import { ArchiveBoxIcon, ChevronRightIcon, ClockIcon, DocumentTextIcon, PlayIcon, SearchIcon, XMarkIcon } from './Icons';

export interface AutomationSheetProps {
  /** 当前项目 ID；为 null（全部项目）时自动提供项目切换条并默认选中第一个项目。 */
  projectID: string | null;
  /** 深链定位的自动化 ID（如 #/automations/:id）；非空时展开对应运行记录。 */
  initialAutomationID?: string | null;
  /** 选中某条自动化或返回列表时同步外部路由。 */
  onSelectAutomation?: (id: string | null) => void;
  /** 为 true 时内联渲染在主区 .home-list 容器内，不再包 SheetFrame 弹窗。 */
  inline?: boolean;
  onClose?: () => void;
  /** 打开某次运行产生的会话；由调用方负责路由跳转。 */
  onOpenThread: (threadID: string) => void;
}

/** 运行耗时文案，如「12s」「3m 05s」「1h 02m」；未结束或时间异常时返回空串。 */
function runDurationText(run: RemoteAutomationExtRun): string {
  if (!run.startedAt || !run.finishedAt) return '';
  const started = new Date(run.startedAt).getTime();
  const finished = new Date(run.finishedAt).getTime();
  if (!Number.isFinite(started) || !Number.isFinite(finished) || finished < started) return '';
  const seconds = Math.round((finished - started) / 1000);
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ${String(seconds % 60).padStart(2, '0')}s`;
  return `${Math.floor(minutes / 60)}h ${String(minutes % 60).padStart(2, '0')}m`;
}

const CARD_CLASS =
  'rounded-2xl border border-[var(--border)] bg-[var(--card)] p-3.5 space-y-2.5';
const SMALL_BUTTON_CLASS =
  'min-h-[32px] px-2.5 rounded-xl text-mc-caption font-medium border border-[var(--border)] bg-[var(--card)] ' +
  'text-[var(--foreground)] hover:bg-[var(--mc-overlay-hover)] disabled:opacity-45 transition';
const UNREAD_BADGE_CLASS =
  'inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded-full bg-[var(--primary)] px-1 ' +
  'text-mc-caption font-bold leading-none text-white';

export const AutomationSheet: React.FC<AutomationSheetProps> = ({
  projectID,
  initialAutomationID,
  onSelectAutomation,
  inline = false,
  onClose,
  onOpenThread
}) => {
  const t = useMessages(automationMessages);
  const tc = useMessages(commonMessages);
  const filterOptions: readonly { value: AutomationStatusFilter; label: string }[] = [
    { value: 'all', label: t.filterAll },
    { value: 'failed', label: t.filterFailed },
    { value: 'paused', label: t.filterPaused }
  ];
  const originOptions: readonly { value: AutomationOriginFilter; label: string }[] = [
    { value: 'all', label: t.originAll },
    { value: 'steward', label: t.originSteward }
  ];
  const api = useRemoteAutomationApi();
  // 项目列表用于新建时选择归属项目，并在「全部项目」范围下提供紧凑项目切换条。
  const { projects } = useRemoteStatic();
  const availableProjects = useMemo(() => {
    const picked = pickableProjects(projects);
    return picked.length > 0 ? picked : projects;
  }, [projects]);
  const [fallbackProjectID, setFallbackProjectID] = useState<string | null>(null);
  const effectiveProjectID = useMemo(() => {
    if (projectID) return projectID;
    if (fallbackProjectID && availableProjects.some((project) => project.id === fallbackProjectID)) {
      return fallbackProjectID;
    }
    return availableProjects[0]?.id ?? null;
  }, [availableProjects, fallbackProjectID, projectID]);

  const { automations, loading, error, reload } = useProjectAutomations(effectiveProjectID);
  const [activeID, setActiveID] = useState<string | null>(() => initialAutomationID ?? null);
  const [includeArchived, setIncludeArchived] = useState(false);
  const prevProjectIDRef = useRef<string | null>(projectID);

  useEffect(() => {
    if (initialAutomationID) {
      setActiveID(initialAutomationID);
      setIncludeArchived(false);
      setEditor(null);
      setActionError(null);
      setNotice(null);
    } else if (initialAutomationID === null) {
      setActiveID(null);
    }
  }, [initialAutomationID]);

  useEffect(() => {
    if (prevProjectIDRef.current === projectID) return;
    prevProjectIDRef.current = projectID;
    setActiveID(null);
    setIncludeArchived(false);
    setEditor(null);
    setActionError(null);
    setNotice(null);
    onSelectAutomation?.(null);
  }, [onSelectAutomation, projectID]);

  useEffect(() => {
    if (
      projectID !== null ||
      !initialAutomationID ||
      loading ||
      !api.supportsList ||
      availableProjects.length <= 1
    ) {
      return;
    }
    if (automations.some((item) => item.id === initialAutomationID)) return;

    let cancelled = false;
    void (async () => {
      for (const candidate of availableProjects) {
        if (candidate.id === effectiveProjectID) continue;
        try {
          const list = await api.listAutomations(candidate.id);
          if (cancelled) return;
          if (list.some((item) => item.id === initialAutomationID)) {
            setFallbackProjectID(candidate.id);
            return;
          }
        } catch {
          // 忽略单个项目读取失败，继续检查其余项目。
        }
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [api, automations, availableProjects, effectiveProjectID, initialAutomationID, loading, projectID]);
  const {
    runs,
    loading: runsLoading,
    error: runsError,
    reload: reloadRuns
  } = useAutomationRuns(activeID, includeArchived);
  const [runningAutomationID, setRunningAutomationID] = useState<string | null>(null);
  const [busyRunID, setBusyRunID] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  // 编辑态：null 表示不在编辑；automation 为 null 表示新建。
  const [editor, setEditor] = useState<{ automation: RemoteAutomationExtAutomation | null } | null>(null);
  const [savingEdit, setSavingEdit] = useState(false);
  const [editError, setEditError] = useState<string | null>(null);
  const [busyAutomationID, setBusyAutomationID] = useState<string | null>(null);
  const [searchQuery, setSearchQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState<AutomationStatusFilter>('all');
  const [originFilter, setOriginFilter] = useState<AutomationOriginFilter>('all');
  // 删除与重置需要二次确认，对应桌面端的 confirmDelete 流程。
  const [confirm, setConfirm] = useState<{
    kind: 'delete' | 'reset';
    automation: RemoteAutomationExtAutomation;
  } | null>(null);

  const active = useMemo(() => automations.find((item) => item.id === activeID) ?? null, [automations, activeID]);
  const filteredAutomations = useMemo(
    () => filterAutomations(automations, searchQuery, statusFilter, originFilter),
    [automations, searchQuery, statusFilter, originFilter]
  );
  const clearFilters = useCallback(() => {
    setSearchQuery('');
    setStatusFilter('all');
    setOriginFilter('all');
  }, []);

  const openRuns = useCallback(
    (item: RemoteAutomationExtAutomation) => {
      setActiveID(item.id);
      setActionError(null);
      setNotice(null);
      onSelectAutomation?.(item.id);
    },
    [onSelectAutomation]
  );

  const backToList = useCallback(() => {
    setActiveID(null);
    setIncludeArchived(false);
    setActionError(null);
    setNotice(null);
    onSelectAutomation?.(null);
  }, [onSelectAutomation]);

  const handleRunNow = useCallback(
    async (automationID: string) => {
      if (runningAutomationID) return;
      setRunningAutomationID(automationID);
      setActionError(null);
      setNotice(null);
      try {
        await api.runNow(automationID);
        setNotice(t.runTriggeredNotice);
        reload();
        if (activeID === automationID) reloadRuns();
      } catch (err: unknown) {
        setActionError(err instanceof Error ? err.message : t.startRunFailed);
      } finally {
        setRunningAutomationID(null);
      }
    },
    [activeID, api, reload, reloadRuns, runningAutomationID, t]
  );

  const handleMarkRead = useCallback(
    async (runID: string) => {
      setBusyRunID(runID);
      setActionError(null);
      try {
        await api.markRunRead(runID);
        reload();
        reloadRuns();
      } catch (err: unknown) {
        setActionError(err instanceof Error ? err.message : t.markReadFailed);
      } finally {
        setBusyRunID(null);
      }
    },
    [api, reload, reloadRuns, t]
  );

  const handleArchive = useCallback(
    async (run: RemoteAutomationExtRun) => {
      setBusyRunID(run.id);
      setActionError(null);
      try {
        await api.archiveRun(run.id, !run.archived);
        reloadRuns();
      } catch (err: unknown) {
        setActionError(err instanceof Error ? err.message : run.archived ? t.unarchiveFailed : t.archiveFailed);
      } finally {
        setBusyRunID(null);
      }
    },
    [api, reloadRuns, t]
  );

  const failureText = error || runsError || actionError;

  /** 新建或保存；成功后关闭表单并刷新列表（automations.changed 也会触发一次刷新）。 */
  const handleSubmitEdit = useCallback(
    async (formProjectID: string, input: RemoteAutomationExtInput) => {
      if (savingEdit) return;
      setSavingEdit(true);
      setEditError(null);
      try {
        if (editor?.automation) {
          await api.updateAutomation(editor.automation.id, input, editor.automation.revision);
          setNotice(t.automationSavedNotice);
        } else {
          await api.createAutomation(formProjectID, input);
          if (!projectID && formProjectID) setFallbackProjectID(formProjectID);
          setNotice(t.automationCreatedNotice);
        }
        setEditor(null);
        setActionError(null);
        reload();
      } catch (err: unknown) {
        setEditError(err instanceof Error ? err.message : t.saveAutomationFailed);
      } finally {
        setSavingEdit(false);
      }
    },
    [api, editor, projectID, reload, savingEdit, t]
  );

  /** 暂停/恢复：恢复（enabled=true）时宿主同时清零连续失败计数。 */
  const handleToggleEnabled = useCallback(
    async (item: RemoteAutomationExtAutomation) => {
      if (busyAutomationID) return;
      const nextEnabled = !item.enabled;
      setBusyAutomationID(item.id);
      setActionError(null);
      setNotice(null);
      try {
        await api.setAutomationEnabled(item.id, nextEnabled, item.revision);
        setNotice(nextEnabled ? t.resumedNotice(item.name) : t.pausedNotice(item.name));
        reload();
      } catch (err: unknown) {
        setActionError(err instanceof Error ? err.message : nextEnabled ? t.resumeAutomationFailed : t.pauseAutomationFailed);
      } finally {
        setBusyAutomationID(null);
      }
    },
    [api, busyAutomationID, reload, t]
  );

  /** 确认后执行删除或重置。 */
  const handleConfirmAction = useCallback(async () => {
    if (!confirm) return;
    const { kind, automation } = confirm;
    setBusyAutomationID(automation.id);
    setActionError(null);
    setNotice(null);
    try {
      if (kind === 'delete') {
        await api.deleteAutomation(automation.id);
        setNotice(t.deletedNotice(automation.name));
      } else {
        await api.resetAutomation(automation.id, automation.revision);
        setNotice(t.resetNotice(automation.name));
      }
      setConfirm(null);
      reload();
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : kind === 'delete' ? t.deleteAutomationFailed : t.resetAutomationFailed);
    } finally {
      setBusyAutomationID(null);
    }
  }, [api, confirm, reload, t]);

  const projectSwitcher =
    projectID === null && availableProjects.length > 0 && !activeID && !editor ? (
      <div className="filter-row !mt-0 py-1" role="toolbar" aria-label={t.selectProjectAria}>
        {availableProjects.map((project) => {
          const selected = effectiveProjectID === project.id;
          return (
            <button
              key={project.id}
              type="button"
              className={`filter-chip touch-hit-44 ${selected ? 'filter-chip--active' : ''}`}
              aria-pressed={selected}
              onClick={() => {
                setFallbackProjectID(project.id);
                setActiveID(null);
                setIncludeArchived(false);
                setActionError(null);
                setNotice(null);
              }}
            >
              <span>{project.name}</span>
            </button>
          );
        })}
      </div>
    ) : null;

  const filterControls =
    !activeID && !editor ? (
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div className="search-field min-w-0 sm:max-w-xs sm:flex-1">
          <SearchIcon className="h-4 w-4 shrink-0 text-muted" aria-hidden="true" />
          <input
            type="search"
            value={searchQuery}
            onChange={(event) => setSearchQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Escape' && searchQuery) {
                setSearchQuery('');
              }
            }}
            placeholder={t.filterAutomationsPlaceholder}
            aria-label={t.filterAutomationsPlaceholder}
            className="text-base sm:text-sm"
            enterKeyHint="search"
            autoComplete="off"
          />
          {searchQuery && (
            <button
              type="button"
              className="search-field__clear touch-hit-44"
              aria-label={t.clearSearchAria}
              onClick={() => setSearchQuery('')}
            >
              <XMarkIcon className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="filter-row !mt-0" role="toolbar" aria-label={t.filterStatusAria}>
            {filterOptions.map((option) => {
              const selected = statusFilter === option.value;
              return (
                <button
                  key={option.value}
                  type="button"
                  className={`filter-chip touch-hit-44 ${selected ? 'filter-chip--active' : ''}`}
                  aria-pressed={selected}
                  onClick={() => setStatusFilter(option.value)}
                >
                  <span>{option.label}</span>
                </button>
              );
            })}
          </div>
          <div className="filter-row !mt-0" role="toolbar" aria-label={t.filterOriginAria}>
            {originOptions.map((option) => {
              const selected = originFilter === option.value;
              return (
                <button
                  key={option.value}
                  type="button"
                  className={`filter-chip touch-hit-44 ${selected ? 'filter-chip--active' : ''}`}
                  aria-pressed={selected}
                  onClick={() => setOriginFilter(option.value)}
                >
                  <span>{option.label}</span>
                </button>
              );
            })}
          </div>
        </div>
      </div>
    ) : null;

  const panelBody = (
    <>
      {inline ? (
        <div className="home-toolbar flex flex-col gap-2">
          <div className="flex items-center justify-between gap-3">
            <div className="flex min-w-0 items-center gap-2">
              {activeID && (
                <button
                  type="button"
                  className="icon-button"
                  onClick={backToList}
                  aria-label={t.backToListAria}
                  title={t.backToListAria}
                >
                  <ChevronRightIcon className="h-4 w-4 rotate-180" />
                </button>
              )}
              <div className="min-w-0">
                <div className="flex min-w-0 items-center gap-1.5">
                  <h2 id="automation-sheet-title" className="text-sm font-semibold text-[var(--foreground)] truncate">
                    {active ? active.name : t.automationTitle}
                  </h2>
                  {active && isStewardOrigin(active.origin) && (
                    <span className="shrink-0 rounded bg-[var(--mc-accent-subtle)] px-1.5 py-0.5 text-micro font-medium text-[var(--primary)]">
                      {t.originSteward}
                    </span>
                  )}
                </div>
                {!activeID && (
                  <p className="text-mc-caption text-[var(--foreground-muted)] truncate">
                    {effectiveProjectID
                      ? t.projectAutomationsCount(
                          availableProjects.find((project) => project.id === effectiveProjectID)?.name ?? t.currentProject,
                          automations.length
                        )
                      : t.noAvailableProjects}
                  </p>
                )}
              </div>
            </div>
            {api.supportsCreate && !editor && !activeID && effectiveProjectID && (
              <button
                type="button"
                className="min-h-[36px] touch-hit-44 shrink-0 rounded-xl bg-[var(--primary)] px-3 text-mc-caption font-semibold text-white transition"
                onClick={() => {
                  setEditor({ automation: null });
                  setEditError(null);
                }}
              >
                {t.newAutomation}
              </button>
            )}
          </div>
          {projectSwitcher}
          {filterControls}
        </div>
      ) : (
        <>
          <div className="sheet-handle" aria-hidden="true" />
          {/* 标题栏：二级页显示返回 */}
          <div className="flex items-center justify-between gap-3 mb-4">
            <div className="flex min-w-0 items-center gap-2">
              {activeID && (
                <button
                  type="button"
                  className="icon-button"
                  onClick={backToList}
                  aria-label={t.backToListAria}
                  title={t.backToListAria}
                >
                  <ChevronRightIcon className="h-4 w-4 rotate-180" />
                </button>
              )}
              <div className="min-w-0">
                <p className="eyebrow">{t.automationTitle}</p>
                <div className="flex min-w-0 items-center gap-1.5">
                  <h2 id="automation-sheet-title" className="sheet-title truncate">
                    {active ? active.name : t.automationsAndRunsTitle}
                  </h2>
                  {active && isStewardOrigin(active.origin) && (
                    <span className="shrink-0 rounded bg-[var(--mc-accent-subtle)] px-1.5 py-0.5 text-micro font-medium text-[var(--primary)]">
                      {t.originSteward}
                    </span>
                  )}
                </div>
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              {api.supportsCreate && !editor && !activeID && effectiveProjectID && (
                <button
                  type="button"
                  className="min-h-[32px] touch-hit-44 rounded-xl bg-[var(--primary)] px-3 text-mc-caption font-semibold text-white transition"
                  onClick={() => {
                    setEditor({ automation: null });
                    setEditError(null);
                  }}
                >
                  {t.newAutomation}
                </button>
              )}
              <button type="button" className="icon-button" onClick={onClose} aria-label={t.closePanelAria} title={tc.close}>
                <XMarkIcon className="h-4 w-4" />
              </button>
            </div>
          </div>
          {projectSwitcher && <div className="mb-3">{projectSwitcher}</div>}
          {filterControls && <div className="mb-3">{filterControls}</div>}
        </>
      )}

      <div className={inline ? 'home-list__scroll gutter-x pt-1' : ''}>
        {/* 编辑态：表单占满面板，避免窄屏嵌套弹窗 */}
        {editor && (
          <AutomationEditForm
            automation={editor.automation}
            projects={availableProjects}
            defaultProjectID={effectiveProjectID ?? ''}
            saving={savingEdit}
            error={editError}
            onCancel={() => {
              setEditor(null);
              setEditError(null);
            }}
            onSubmit={(formProjectID, input) => void handleSubmitEdit(formProjectID, input)}
          />
        )}

        {active && (
          <p className="mb-3 text-xs text-[var(--foreground-muted)]">
            {t.scheduleAndState(active.scheduleText, active.enabled)}
          </p>
        )}

        {notice && (
          <div className="inline-alert" role="status" aria-live="polite">
            <span className="min-w-0 select-text break-words">{notice}</span>
          </div>
        )}

        {failureText && (
          <div className="inline-alert inline-alert--danger" role="alert">
            <span className="min-w-0 select-text break-words">{failureText}</span>
            <button
              type="button"
              className="inline-alert__action"
              onClick={() => {
                setActionError(null);
                reload();
                reloadRuns();
              }}
            >
              {tc.retry}
            </button>
          </div>
        )}

        {/* 一级：自动化列表（编辑时隐藏，让表单独占面板） */}
        {!activeID && !editor && (
          <>
            {!api.supportsList ? (
              <div className="empty-state">
                <div className="empty-state__icon"><ClockIcon className="h-6 w-6" aria-hidden="true" /></div>
                <h2>{t.unsupportedMacTitle}</h2>
                <p>{t.unsupportedMacDesc}</p>
              </div>
            ) : !effectiveProjectID ? (
              <div className="empty-state">
                <div className="empty-state__icon"><ClockIcon className="h-6 w-6" aria-hidden="true" /></div>
                <h2>{t.noAvailableProjects}</h2>
                <p>{t.noAvailableProjectsDesc}</p>
              </div>
            ) : loading ? (
              <p className="py-8 text-center text-xs text-[var(--foreground-muted)]">{tc.loading}</p>
            ) : automations.length === 0 ? (
              <div className="empty-state">
                <div className="empty-state__icon"><ClockIcon className="h-6 w-6" aria-hidden="true" /></div>
                <h2>{t.noAutomationsInProject}</h2>
                {api.supportsCreate ? (
                  <button
                    type="button"
                    className="primary-button"
                    onClick={() => {
                      setEditor({ automation: null });
                      setEditError(null);
                    }}
                  >
                    {t.newAutomation}
                  </button>
                ) : (
                  <p>{t.desktopOnlyCreateDesc}</p>
                )}
              </div>
            ) : filteredAutomations.length === 0 ? (
              <div className="empty-state">
                <div className="empty-state__icon"><SearchIcon className="h-6 w-6" aria-hidden="true" /></div>
                <h2>{t.noMatchingAutomations}</h2>
                <button
                  type="button"
                  className="secondary-button"
                  onClick={clearFilters}
                >
                  {t.clearFilters}
                </button>
              </div>
            ) : (
              <div className="space-y-3 pb-2">
                {filteredAutomations.map((item) => (
                  <article key={item.id} className={CARD_CLASS}>
                    <div className="flex items-center justify-between gap-2">
                      <button
                        type="button"
                        className="flex min-w-0 items-center gap-1.5 text-left text-xs font-semibold text-[var(--foreground)]"
                        onClick={() => openRuns(item)}
                        title={t.viewRunsTitle}
                      >
                        <span className="truncate">{item.name}</span>
                        {isStewardOrigin(item.origin) && (
                          <span className="shrink-0 rounded bg-[var(--mc-accent-subtle)] px-1.5 py-0.5 text-micro font-medium text-[var(--primary)]">
                            {t.originSteward}
                          </span>
                        )}
                        {item.unreadCount > 0 && (
                          <span className={UNREAD_BADGE_CLASS} aria-label={t.unreadRunsAria(item.unreadCount)}>
                            {item.unreadCount > 99 ? '99+' : item.unreadCount}
                          </span>
                        )}
                      </button>
                      <span
                        className={`shrink-0 rounded px-1.5 py-0.5 text-mc-caption font-medium ${
                          item.enabled
                            ? 'bg-[color-mix(in_srgb,var(--mc-success)_14%,transparent)] text-[var(--mc-success)]'
                            : 'bg-[var(--mc-overlay-hover)] text-[var(--foreground-muted)]'
                        }`}
                      >
                        {item.enabled ? t.enabledBadge : t.disabledBadge}
                      </span>
                    </div>

                    <p className="text-mc-caption text-[var(--foreground-muted)]">{item.scheduleText}</p>

                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="min-w-0 flex-1 truncate text-mc-caption text-[var(--foreground-muted)]">
                        {item.lastRunAt ? t.lastRunAt(formatRelativeTime(item.lastRunAt)) : t.neverRun}
                      </span>
                      <div className="flex flex-wrap items-center justify-end gap-1.5">
                        {api.supportsRuns && (
                          <button type="button" className={SMALL_BUTTON_CLASS} onClick={() => openRuns(item)}>
                            {t.runHistory}
                          </button>
                        )}
                        {api.supportsRun && (
                          <button
                            type="button"
                            className={SMALL_BUTTON_CLASS}
                            onClick={() => void handleRunNow(item.id)}
                            disabled={runningAutomationID === item.id}
                          >
                            <span className="inline-flex items-center gap-1">
                              <PlayIcon className="h-3 w-3" />
                              {runningAutomationID === item.id ? t.starting : t.runNow}
                            </span>
                          </button>
                        )}
                        {api.supportsUpdate && (
                          <button
                            type="button"
                            className={SMALL_BUTTON_CLASS}
                            onClick={() => {
                              setEditor({ automation: item });
                              setEditError(null);
                            }}
                          >
                            {t.edit}
                          </button>
                        )}
                        {api.supportsSetEnabled && (
                          <button
                            type="button"
                            className={SMALL_BUTTON_CLASS}
                            onClick={() => void handleToggleEnabled(item)}
                            disabled={busyAutomationID === item.id}
                          >
                            {item.enabled ? t.pause : t.resume}
                          </button>
                        )}
                        {api.supportsReset && (
                          <button
                            type="button"
                            className={SMALL_BUTTON_CLASS}
                            onClick={() => setConfirm({ kind: 'reset', automation: item })}
                            disabled={busyAutomationID === item.id}
                          >
                            {t.reset}
                          </button>
                        )}
                        {api.supportsDelete && (
                          <button
                            type="button"
                            className={SMALL_BUTTON_CLASS}
                            onClick={() => setConfirm({ kind: 'delete', automation: item })}
                            disabled={busyAutomationID === item.id}
                          >
                            {tc.delete}
                          </button>
                        )}
                      </div>
                    </div>
                  </article>
                ))}
              </div>
            )}
          </>
        )}

        {/* 二级：运行记录 */}
        {activeID && (
          <>
            <div className="mb-3 flex items-center justify-between gap-3">
              <div className="min-w-0">
                <p className="text-xs font-semibold text-[var(--foreground)]">{t.runHistory}</p>
                <p className="text-mc-caption leading-relaxed text-[var(--foreground-muted)]">
                  {t.runsDescription}
                </p>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={includeArchived}
                aria-label={t.toggleShowArchivedAria}
                onClick={() => setIncludeArchived((value) => !value)}
                className={`touch-hit-44 relative h-5 w-9 shrink-0 rounded-full transition focus-visible:ring-2 focus-visible:ring-[var(--primary)] ${
                  includeArchived ? 'bg-mc-accent' : 'bg-[var(--border)]'
                }`}
              >
                <span
                  className={`absolute left-0.5 top-0.5 h-4 w-4 rounded-full bg-white transition-transform ${
                    includeArchived ? 'translate-x-4' : ''
                  }`}
                />
              </button>
            </div>
            {includeArchived && (
              <p className="mb-3 text-mc-caption text-[var(--foreground-muted)]">{t.showingArchivedHint}</p>
            )}

            {runsLoading && runs.length === 0 && (
              <p className="py-8 text-center text-xs text-[var(--foreground-muted)]">{tc.loading}</p>
            )}
            {!runsLoading && runs.length === 0 && (
              <div className="empty-state">
                <div className="empty-state__icon"><DocumentTextIcon className="h-6 w-6" aria-hidden="true" /></div>
                <h2>{t.noRunHistory}</h2>
                <p>{t.noRunHistoryDesc}</p>
              </div>
            )}

            <div className="space-y-3 pb-2">
              {runs.map((run) => {
                const status = automationRunStatusInfo(run.status);
                const duration = runDurationText(run);
                const busy = busyRunID === run.id;
                return (
                  <article key={run.id} className={CARD_CLASS}>
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-1.5">
                        {!run.read && (
                          <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--primary)]" aria-label={t.unreadAria} />
                        )}
                        <span className={`text-mc-caption font-semibold ${status.className}`}>{status.label}</span>
                        <span className="truncate text-mc-caption text-[var(--foreground-muted)]">
                          {formatRelativeTime(run.startedAt) || t.unknownTime}
                        </span>
                        {run.archived && (
                          <span className="shrink-0 rounded bg-[var(--mc-overlay-hover)] px-1.5 py-0.5 text-mc-caption text-[var(--foreground-muted)]">
                            {t.archivedBadge}
                          </span>
                        )}
                      </div>
                      {duration && (
                        <span className="shrink-0 text-mc-caption text-[var(--foreground-muted)]">{duration}</span>
                      )}
                    </div>

                    {(run.error || run.summary) && (
                      <p
                        className={`whitespace-pre-wrap break-words text-mc-caption leading-relaxed ${
                          run.error ? 'text-[var(--mc-danger)]' : 'text-[var(--foreground)]'
                        }`}
                      >
                        {run.error || run.summary}
                      </p>
                    )}

                    <div className="flex flex-wrap items-center gap-2">
                      {run.threadID && (
                        <button type="button" className={SMALL_BUTTON_CLASS} onClick={() => onOpenThread(run.threadID!)}>
                          {t.openChat}
                        </button>
                      )}
                      {!run.read && api.supportsMarkRead && (
                        <button
                          type="button"
                          className={SMALL_BUTTON_CLASS}
                          onClick={() => void handleMarkRead(run.id)}
                          disabled={busy}
                        >
                          {t.markAsRead}
                        </button>
                      )}
                      {api.supportsArchiveRun && (
                        <button
                          type="button"
                          className={SMALL_BUTTON_CLASS}
                          onClick={() => void handleArchive(run)}
                          disabled={busy}
                        >
                          <span className="inline-flex items-center gap-1">
                            <ArchiveBoxIcon className="h-3 w-3" />
                            {run.archived ? t.unarchive : t.archive}
                          </span>
                        </button>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
          </>
        )}
      </div>

      {/* 删除与重置的二次确认 */}
      <ConfirmDialog
        isOpen={confirm !== null}
        title={confirm?.kind === 'delete' ? t.deleteAutomationTitle : t.resetFailuresTitle}
        message={
          confirm?.kind === 'delete'
            ? t.deleteAutomationMessage(confirm.automation.name)
            : t.resetFailuresMessage(confirm?.automation.name ?? '')
        }
        confirmLabel={confirm?.kind === 'delete' ? t.confirmDeleteButton : t.confirmResetButton}
        confirmVariant={confirm?.kind === 'delete' ? 'danger' : 'primary'}
        isLoading={busyAutomationID !== null}
        onConfirm={() => void handleConfirmAction()}
        onCancel={() => {
          if (busyAutomationID !== null) return;
          setConfirm(null);
        }}
      />
    </>
  );

  if (inline) {
    return <div className="home-list min-h-0 flex-1">{panelBody}</div>;
  }

  return (
    <SheetFrame
      onRequestClose={() => onClose?.()}
      size="bare"
      cardClassName="settings-sheet max-h-[calc(var(--app-height,100dvh)-32px)] overflow-y-auto overflow-x-hidden"
      labelledBy="automation-sheet-title"
    >
      {panelBody}
    </SheetFrame>
  );
};

export const AutomationPanel: React.FC<Omit<AutomationSheetProps, 'inline'>> = (props) => (
  <AutomationSheet {...props} inline />
);
