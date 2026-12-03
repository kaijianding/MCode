import { SheetFrame } from '../sheet/SheetFrame';
// 撤销此轮改动：先预览这一轮会还原哪些文件、哪些文件因为之后又被改过而保留，确认后才落盘。
// 对应桌面端 internal/ui/revert_dialog.go（openRevertPreview / confirmRevert）。

import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useMessages } from '../../i18n/LanguageProvider';
import { commonMessages } from '../../i18n/messages/common';
import { threadMessages } from '../../i18n/messages/thread';
import { useRemoteRevertApi } from '../../context/remoteRevertApi';
import type {
  RemoteThreadsRevertApplyResult,
  RemoteThreadsRevertPreviewResult
} from '../../types/generated';
import { ExclamationTriangleIcon, XMarkIcon } from '../Icons';

export interface RevertTurnSheetProps {
  isOpen: boolean;
  threadID: string;
  turnID: string;
  /** 会话运行中：宿主会拒绝撤销，按钮直接禁用并说明原因（与桌面同逻辑） */
  isRunning?: boolean;
  onClose: () => void;
  /** 撤销成功后回调，由调用方刷新时间线与提示 */
  onReverted?: (result: RemoteThreadsRevertApplyResult) => void;
}

// 预览里最多直接列出的文件数量，其余折叠成计数
const MAX_LISTED_FILES = 12;

export const RevertTurnSheet: React.FC<RevertTurnSheetProps> = ({
  isOpen,
  threadID,
  turnID,
  isRunning = false,
  onClose,
  onReverted
}) => {
  const t = useMessages(threadMessages);
  const c = useMessages(commonMessages);
  const { supported, preview: previewRevert, apply: applyRevert } = useRemoteRevertApi();

  const [preview, setPreview] = useState<RemoteThreadsRevertPreviewResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [executing, setExecuting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // 成功后的结果：sheet 留在这里显示还原/保留的数量，点「完成」才关闭
  const [applied, setApplied] = useState<RemoteThreadsRevertApplyResult | null>(null);

  const requestRef = useRef(0);
  const mountedRef = useRef(true);

  const loadPreview = useCallback(async () => {
    if (!supported) {
      setError(t.revertUnsupported);
      return;
    }
    const requestID = ++requestRef.current;
    setLoading(true);
    setError(null);
    try {
      const result = await previewRevert(threadID, turnID);
      if (!mountedRef.current || requestID !== requestRef.current) return;
      setPreview(result);
    } catch (err) {
      if (!mountedRef.current || requestID !== requestRef.current) return;
      setPreview(null);
      setError(err instanceof Error ? err.message : t.revertPreviewFailed);
    } finally {
      if (mountedRef.current && requestID === requestRef.current) setLoading(false);
    }
  }, [previewRevert, supported, t, threadID, turnID]);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      requestRef.current += 1;
    };
  }, []);

  // 打开时拉预览；关闭时清空状态并作废在途请求
  useEffect(() => {
    if (isOpen) {
      void loadPreview();
      return;
    }
    requestRef.current += 1;
    setPreview(null);
    setLoading(false);
    setExecuting(false);
    setError(null);
    setApplied(null);
  }, [isOpen, loadPreview]);

  const requestClose = useCallback(() => {
    if (executing) return;
    onClose();
  }, [executing, onClose]);

  const handleApply = useCallback(async () => {
    if (executing || !preview || isRunning || preview.restorableCount === 0) return;
    setExecuting(true);
    setError(null);
    try {
      const result = await applyRevert(threadID, turnID);
      if (!mountedRef.current) return;
      if (!result.ok) {
        setError(t.revertNoFilesRestored);
        return;
      }
      setApplied(result);
      onReverted?.(result);
    } catch (err) {
      if (!mountedRef.current) return;
      setError(err instanceof Error ? err.message : t.revertApplyFailed);
    } finally {
      if (mountedRef.current) setExecuting(false);
    }
  }, [applyRevert, executing, isRunning, onReverted, preview, t, threadID, turnID]);

  if (!isOpen) return null;

  const restorableFiles = preview ? preview.files.filter((file) => file.restorable) : [];
  const keptFiles = preview ? preview.files.filter((file) => !file.restorable) : [];
  const busy = loading || executing;
  const nothingToRevert = Boolean(preview && preview.restorableCount === 0);

  return (
    <SheetFrame onRequestClose={requestClose} size="panel" labelledBy="revert-sheet-title">
        <div className="sheet-handle shrink-0" aria-hidden="true" />

        <div className="flex shrink-0 items-start justify-between gap-3 min-w-0 w-full mb-3">
          <div className="min-w-0 flex-1">
            <p className="eyebrow truncate">{t.fileChangesEyebrow}</p>
            <h2 id="revert-sheet-title" className="mt-0.5 text-headline font-bold text-[var(--foreground)]">
              {t.revertTurnTitle}
            </h2>
            <p className="mt-1 text-xs text-[var(--foreground-muted)]">
              {t.revertTurnDesc}
            </p>
          </div>
          <button
            type="button"
            onClick={requestClose}
            disabled={executing}
            aria-label={c.close}
            title={c.close}
            className="icon-button shrink-0 min-h-[44px] min-w-[44px] disabled:opacity-40"
          >
            <XMarkIcon className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 min-h-0 overflow-y-auto overflow-x-hidden min-w-0 max-w-full w-full pr-0.5 space-y-3">
          {loading && (
            <div className="empty-state">
              <span className="loading-spinner mb-1" />
              <h2>{t.revertReadingTitle}</h2>
              <p className="text-xs text-[var(--foreground-muted)]">{t.revertReadingDesc}</p>
            </div>
          )}

          {!loading && applied && (
            <div className="inline-alert" role="status">
              <span className="break-words select-text">
                {t.revertAppliedSummary(applied.restorableCount, applied.keptCount)}
              </span>
            </div>
          )}

          {!loading && !applied && preview && (
            <>
              <p className="text-xs font-semibold text-[var(--foreground)]">
                {t.revertPreviewSummary(preview.restorableCount, preview.keptCount, preview.total)}
              </p>

              {restorableFiles.length > 0 && (
                <div className="p-3 rounded-xl border border-[var(--border)] bg-[var(--card)] space-y-1.5">
                  <p className="text-xs font-semibold text-[var(--foreground)]">{t.willRestore}</p>
                  <ul className="space-y-1">
                    {restorableFiles.slice(0, MAX_LISTED_FILES).map((file) => (
                      <li key={file.path} className="flex items-start justify-between gap-2 min-w-0">
                        <span className="font-mono text-mc-caption text-[var(--foreground)] break-all min-w-0">
                          {file.path}
                        </span>
                        <span className="shrink-0 font-mono text-mc-caption text-[var(--foreground-muted)]">
                          +{file.additions} −{file.deletions}
                        </span>
                      </li>
                    ))}
                    {restorableFiles.length > MAX_LISTED_FILES && (
                      <li className="text-mc-caption text-[var(--foreground-muted)]">
                        {t.moreFiles(restorableFiles.length - MAX_LISTED_FILES)}
                      </li>
                    )}
                  </ul>
                </div>
              )}

              {keptFiles.length > 0 && (
                <div className="p-3 rounded-xl border border-[var(--border)] bg-[var(--card)] space-y-1.5">
                  <p className="text-xs font-semibold text-[var(--foreground)]">{t.keptUnchangedCount(keptFiles.length)}</p>
                  <ul className="space-y-1">
                    {keptFiles.slice(0, MAX_LISTED_FILES).map((file) => (
                      <li key={file.path} className="min-w-0">
                        <span className="font-mono text-mc-caption text-[var(--foreground-muted)] break-all">
                          {file.path}
                        </span>
                        <span className="block text-mc-caption text-[var(--foreground-muted)]">{t.revertKeptReason}</span>
                      </li>
                    ))}
                    {keptFiles.length > MAX_LISTED_FILES && (
                      <li className="text-mc-caption text-[var(--foreground-muted)]">
                        {t.moreFiles(keptFiles.length - MAX_LISTED_FILES)}
                      </li>
                    )}
                  </ul>
                </div>
              )}

              {nothingToRevert && (
                <p className="text-xs text-[var(--foreground-muted)] leading-relaxed">
                  {t.nothingToRevertDesc}
                </p>
              )}

              {isRunning && (
                <div className="inline-alert" role="status">
                  <div className="flex items-start gap-2 min-w-0 flex-1">
                    <ExclamationTriangleIcon className="w-4 h-4 shrink-0 mt-0.5 text-[var(--warning-foreground)]" />
                    <span className="break-words select-text">
                      {t.revertBlockedRunning}
                    </span>
                  </div>
                </div>
              )}
            </>
          )}

          {error && (
            <div className="inline-alert inline-alert--danger" role="alert">
              <div className="flex items-start gap-2 min-w-0 flex-1">
                <ExclamationTriangleIcon className="w-4 h-4 shrink-0 mt-0.5 text-[var(--danger-foreground)]" />
                <span className="break-words select-text">{error}</span>
              </div>
              <button
                type="button"
                onClick={() => void loadPreview()}
                disabled={busy}
                className="inline-alert__action min-h-[44px] px-2 flex items-center"
              >
                {c.retry}
              </button>
            </div>
          )}
        </div>

        <div className="mt-3 shrink-0 border-t border-[var(--border)] pt-3 min-w-0 max-w-full w-full flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={requestClose}
            disabled={executing}
            className="min-h-[44px] px-3 rounded-xl text-xs font-medium border border-[var(--border)] bg-[var(--card)] text-[var(--foreground)] disabled:opacity-50 transition"
          >
            {applied ? t.done : c.cancel}
          </button>
          {!applied && (
            <button
              type="button"
              onClick={() => void handleApply()}
              disabled={busy || isRunning || nothingToRevert || !preview}
              className="primary-button min-h-[44px] min-w-[88px] disabled:opacity-50"
            >
              {executing ? t.reverting : t.revertTurnTitle}
            </button>
          )}
        </div>
    </SheetFrame>
  );
};
