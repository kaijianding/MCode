// 移到 worktree 抽屉：先预览可移到 worktree 的条件与建议分支名，确认后调用 threads.worktree.execute

import React, { useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';
import { useMessages } from '../../i18n/LanguageProvider';
import { commonMessages } from '../../i18n/messages/common';
import { threadMessages } from '../../i18n/messages/thread';
import type { RuntimeWorktreeExecuteResult, RuntimeWorktreePreviewResult } from '../../types/generated';
import { useRemoteStatic } from '../../context/RemoteContext';
import { SheetFrame } from '../sheet/SheetFrame';
import { MenuSheetHeader } from './menu/MenuSheetHeader';
import type { ThreadMenuPageHandle } from './menu/menuPages';
import { ExclamationTriangleIcon } from '../Icons';

export interface WorktreeMoveSheetProps {
  isOpen: boolean;
  threadID: string;
  threadTitle: string;
  onClose: () => void;
  /** 移到 worktree 成功后回调，由调用方负责关闭菜单与提示 */
  onExecuted?: (result: RuntimeWorktreeExecuteResult, transferFiles: boolean) => void;
}

// 预览里最多直接列出的文件名数量，其余折叠成计数
const MAX_LISTED_FILES = 8;

const INPUT_CLASS = 'pairing-input w-full min-w-0 text-sm font-mono';

/** 内容体：不含遮罩与标题栏，挂载即拉预览；执行中拦截关闭。 */
export const WorktreeMoveSheetBody = React.forwardRef<
  ThreadMenuPageHandle,
  Omit<WorktreeMoveSheetProps, 'isOpen'>
>(function WorktreeMoveSheetBody({ threadID, threadTitle, onClose, onExecuted }, ref) {
  const t = useMessages(threadMessages);
  const c = useMessages(commonMessages);
  const {
    connectionState,
    connectionMessage,
    previewWorktreeMove,
    executeWorktreeMove,
    limitProviderText
  } = useRemoteStatic();

  const [preview, setPreview] = useState<RuntimeWorktreePreviewResult | null>(null);
  const [branch, setBranch] = useState('');
  const [transferFiles, setTransferFiles] = useState(true);
  const [loading, setLoading] = useState(false);
  const [executing, setExecuting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [limitedText, setLimitedText] = useState<string | null>(null);
  const [limitingText, setLimitingText] = useState(false);
  const [limitError, setLimitError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const requestRef = useRef(0);
  const mountedRef = useRef(true);

  const isConnected = connectionState === 'connected';

  const loadPreview = useCallback(async () => {
    if (!isConnected) {
      setError(t.notConnectedToMac(connectionMessage || connectionState));
      return;
    }
    const requestID = ++requestRef.current;
    setLoading(true);
    setError(null);
    try {
      const result = await previewWorktreeMove({ threadID });
      if (!mountedRef.current || requestID !== requestRef.current) return;
      setPreview(result);
      setBranch(result.suggestedBranch || '');
      // 没有未提交改动时默认不转移文件，避免凭空新建空 worktree 分支
      setTransferFiles(result.files.length > 0 || result.untracked.length > 0);
    } catch (err) {
      if (!mountedRef.current || requestID !== requestRef.current) return;
      setPreview(null);
      setError(err instanceof Error ? err.message : t.worktreePreviewFailed);
    } finally {
      if (mountedRef.current && requestID === requestRef.current) setLoading(false);
    }
  }, [connectionMessage, connectionState, isConnected, previewWorktreeMove, t, threadID]);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      requestRef.current += 1;
    };
  }, []);

  // 每次挂载（即每次入栈）拉一次预览；卸载时由 mountedRef 清理作废在途请求
  useEffect(() => {
    void loadPreview();
  }, [loadPreview]);

  const handleLimitText = useCallback(async () => {
    if (limitingText) return;
    setLimitingText(true);
    setLimitError(null);
    setCopied(false);
    try {
      const result = await limitProviderText(threadID);
      if (!mountedRef.current) return;
      setLimitedText(result.text || '');
    } catch (err) {
      if (!mountedRef.current) return;
      setLimitError(err instanceof Error ? err.message : t.handoffPromptFailed);
    } finally {
      if (mountedRef.current) setLimitingText(false);
    }
  }, [limitProviderText, limitingText, t, threadID]);

  const handleCopyLimitedText = useCallback(async () => {
    if (!limitedText) return;
    try {
      await navigator.clipboard.writeText(limitedText);
      if (mountedRef.current) setCopied(true);
    } catch {
      if (mountedRef.current) setLimitError(t.clipboardNotAllowed);
    }
  }, [limitedText, t]);

  const requestClose = useCallback(() => (executing ? false : true), [executing]);

  useImperativeHandle(ref, () => ({ requestClose }), [requestClose]);

  const handleClose = useCallback(() => {
    if (!requestClose()) return;
    onClose();
  }, [onClose, requestClose]);

  const handleExecute = useCallback(async () => {
    if (executing || !preview) return;
    setExecuting(true);
    setError(null);
    try {
      const result = await executeWorktreeMove({
        threadID,
        branch: branch.trim() || undefined,
        transferFiles
      });
      if (!mountedRef.current) return;
      onExecuted?.(result, transferFiles);
    } catch (err) {
      if (!mountedRef.current) return;
      setError(err instanceof Error ? err.message : t.worktreeMoveFailed);
    } finally {
      if (mountedRef.current) setExecuting(false);
    }
  }, [branch, executing, executeWorktreeMove, onExecuted, preview, t, threadID, transferFiles]);

  const eligible = Boolean(preview?.eligible);
  const pendingFiles = preview ? [...preview.files, ...preview.untracked] : [];
  const busy = loading || executing;

  return (
    <div className="flex flex-col flex-1 min-h-0 min-w-0">
      <p className="mb-3 shrink-0 text-xs text-[var(--foreground-muted)] truncate">{threadTitle || t.unnamedChat}</p>

      <div className="flex-1 min-h-0 overflow-y-auto overflow-x-hidden min-w-0 max-w-full w-full pr-0.5 space-y-3">
          {loading && (
            <div className="empty-state">
              <span className="loading-spinner mb-1" />
              <h2>{t.checkingWorkspaceTitle}</h2>
              <p className="text-xs text-[var(--foreground-muted)]">{t.checkingWorkspaceDesc}</p>
            </div>
          )}

          {!loading && preview && !eligible && (
            <>
              <div className="inline-alert inline-alert--danger" role="alert">
                <div className="flex items-start gap-2 min-w-0 flex-1">
                  <ExclamationTriangleIcon className="w-4 h-4 shrink-0 mt-0.5 text-[var(--danger-foreground)]" />
                  <span className="break-words select-text">
                    {preview.reason || t.worktreeNotEligibleFallback}
                  </span>
                </div>
              </div>
              <p className="text-xs text-[var(--foreground-muted)] leading-relaxed">
                {t.worktreeEligibilityHint}
              </p>
            </>
          )}

          {!loading && eligible && preview && (
            <>
              <label className="block space-y-1">
                <span className="text-xs font-semibold text-[var(--foreground)]">{t.branchName}</span>
                <input
                  type="text"
                  value={branch}
                  onChange={(event) => setBranch(event.target.value)}
                  placeholder={preview.suggestedBranch || t.branchPlaceholderFallback}
                  disabled={executing}
                  className={`${INPUT_CLASS} disabled:opacity-60`}
                />
                <span className="block text-mc-caption text-[var(--foreground-muted)] break-all">
                  {t.willCreateAt(preview.worktreePath || t.projectWorktreesDirFallback)}
                </span>
              </label>

              <div className="p-3 rounded-xl border border-[var(--border)] bg-[var(--card)] space-y-1.5">
                <p className="text-xs font-semibold text-[var(--foreground)]">
                  {t.pendingChangesSummary(preview.files.length, preview.untracked.length)}
                </p>
                {pendingFiles.length === 0 ? (
                  <p className="text-mc-caption text-[var(--foreground-muted)]">{t.workspaceCleanHint}</p>
                ) : (
                  <ul className="space-y-0.5">
                    {pendingFiles.slice(0, MAX_LISTED_FILES).map((file) => (
                      <li key={file} className="font-mono text-mc-caption text-[var(--foreground-muted)] break-all">
                        {file}
                      </li>
                    ))}
                    {pendingFiles.length > MAX_LISTED_FILES && (
                      <li className="text-mc-caption text-[var(--foreground-muted)]">
                        {t.moreFiles(pendingFiles.length - MAX_LISTED_FILES)}
                      </li>
                    )}
                  </ul>
                )}
              </div>

              <div className="flex items-center justify-between gap-3 py-1">
                <div className="min-w-0">
                  <p className="text-xs font-semibold text-[var(--foreground)]">{t.transferUncommittedChanges}</p>
                  <p className="text-mc-caption text-[var(--foreground-muted)] leading-relaxed">
                    {t.transferChangesOffHint}
                  </p>
                </div>
                <button
                  type="button"
                  role="switch"
                  aria-checked={transferFiles}
                  aria-label={t.toggleTransferChangesAria}
                  disabled={executing || pendingFiles.length === 0}
                  onClick={() => setTransferFiles((previous) => !previous)}
                  className={`relative h-6 w-11 shrink-0 rounded-full transition disabled:opacity-40 ${
                    transferFiles ? 'bg-[var(--primary)]' : 'bg-[var(--border)]'
                  }`}
                >
                  <span
                    className={`absolute left-0.5 top-0.5 h-5 w-5 rounded-full bg-white transition-transform ${
                      transferFiles ? 'translate-x-5' : ''
                    }`}
                  />
                </button>
              </div>
            </>
          )}

          {/* 交接提示词：迁不进去时给一段可以直接贴到新会话里的精简说明 */}
          {!loading && (
            <div className="pt-2 border-t border-[var(--border)] space-y-2">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold text-[var(--foreground)]">{t.compactHandoffPrompt}</span>
                <button
                  type="button"
                  onClick={() => void handleLimitText()}
                  disabled={busy || limitingText}
                  className="min-h-[36px] px-3 rounded-xl text-xs font-medium border border-[var(--border)] bg-[var(--card)] text-[var(--foreground)] disabled:opacity-50 transition"
                >
                  {limitingText ? t.generating : limitedText ? t.regenerate : t.generate}
                </button>
              </div>
              {limitError && (
                <p className="text-mc-caption text-[var(--danger-foreground)] break-words" role="alert">
                  {limitError}
                </p>
              )}
              {limitedText && (
                <>
                  <textarea
                    value={limitedText}
                    readOnly
                    rows={5}
                    className="pairing-input min-h-24 resize-y w-full min-w-0 text-xs"
                  />
                  <button
                    type="button"
                    onClick={() => void handleCopyLimitedText()}
                    className="min-h-[36px] px-3 rounded-xl text-xs font-medium border border-[var(--border)] bg-[var(--card)] text-[var(--foreground)] transition"
                  >
                    {copied ? c.copied : t.copyPrompt}
                  </button>
                </>
              )}
            </div>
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
          onClick={handleClose}
          disabled={executing}
          className="min-h-[44px] px-3 rounded-xl text-xs font-medium border border-[var(--border)] bg-[var(--card)] text-[var(--foreground)] disabled:opacity-50 transition"
        >
          {c.cancel}
        </button>
        <button
          type="button"
          onClick={() => void handleExecute()}
          disabled={!eligible || busy}
          className="primary-button min-h-[44px] min-w-[88px] disabled:opacity-50"
        >
          {executing ? t.movingEllipsis : t.moveToWorktree}
        </button>
      </div>
    </div>
  );
});

/** 兼容外壳：保留原 props，内部用 SheetFrame + MenuSheetHeader 包住内容体。 */
export const WorktreeMoveSheet: React.FC<WorktreeMoveSheetProps> = ({
  isOpen,
  threadID,
  threadTitle,
  onClose,
  onExecuted
}) => {
  const t = useMessages(threadMessages);
  const bodyRef = useRef<ThreadMenuPageHandle>(null);

  const requestClose = useCallback(() => {
    if (bodyRef.current?.requestClose() === false) return;
    onClose();
  }, [onClose]);

  if (!isOpen) return null;

  return (
    <SheetFrame
      size="panel"
      labelledBy="worktree-sheet-title"
      onRequestClose={requestClose}
      closeOnEscape
    >
      <MenuSheetHeader
        eyebrow={t.workspaceTitle}
        title={t.moveToWorktree}
        labelledBy="worktree-sheet-title"
        leading="close"
        onLeading={requestClose}
      />
      <WorktreeMoveSheetBody
        ref={bodyRef}
        threadID={threadID}
        threadTitle={threadTitle}
        onClose={onClose}
        onExecuted={onExecuted}
      />
    </SheetFrame>
  );
};
