// 项目脚本的新建/编辑表单：名称、命令、可选图标符号、「创建 worktree 时自动运行」开关。
// 字段与校验对齐桌面端脚本编辑弹窗（名称与命令非空、名称不重名），叠在脚本抽屉之上显示。

import React, { useCallback, useEffect, useRef, useState } from 'react';
import { msg } from '../i18n';
import { useMessages } from '../i18n/LanguageProvider';
import { automationMessages } from '../i18n/messages/automation';
import { commonMessages } from '../i18n/messages/common';
import { ExclamationTriangleIcon, XMarkIcon } from './Icons';
import { SheetFrame } from './sheet/SheetFrame';

/** 表单值：id 为空表示新建；symbol 统一用字符串，空串表示不设图标。 */
export interface ScriptDraft {
  id?: string;
  name: string;
  command: string;
  symbol: string;
  runOnWorktreeCreate: boolean;
}

export interface ScriptEditFormProps {
  mode: 'create' | 'edit';
  /** 初始值：编辑时是当前脚本，新建时是空表单。 */
  initial: ScriptDraft;
  /** 除当前编辑项之外已有的脚本名，用于重名校验。 */
  otherNames: string[];
  saving: boolean;
  /** 服务端返回的保存错误原文。 */
  error: string | null;
  onSubmit: (draft: ScriptDraft) => void;
  onCancel: () => void;
}

const NAME_MAX_LENGTH = 256;
const SYMBOL_MAX_LENGTH = 8;

/** 校验表单：返回空串表示可保存，否则是错误原因（与桌面端文案一致）。 */
export function validateScriptDraft(draft: ScriptDraft, otherNames: string[], t = msg(automationMessages)): string {
  const name = draft.name.trim();
  if (!name) return t.scriptNameRequired;
  if (otherNames.some((item) => item.trim() === name)) return t.scriptNameDuplicate;
  if (!draft.command.trim()) return t.scriptCommandRequired;
  return '';
}

export const ScriptEditForm: React.FC<ScriptEditFormProps> = ({
  mode,
  initial,
  otherNames,
  saving,
  error,
  onSubmit,
  onCancel
}) => {
  const t = useMessages(automationMessages);
  const tc = useMessages(commonMessages);
  const [name, setName] = useState(initial.name);
  const [command, setCommand] = useState(initial.command);
  const [symbol, setSymbol] = useState(initial.symbol);
  const [runOnWorktreeCreate, setRunOnWorktreeCreate] = useState(initial.runOnWorktreeCreate);
  const [touched, setTouched] = useState(false);

  const nameRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    nameRef.current?.focus();
  }, []);

  const draft: ScriptDraft = {
    ...(initial.id ? { id: initial.id } : {}),
    name,
    command,
    symbol,
    runOnWorktreeCreate
  };
  const validation = validateScriptDraft(draft, otherNames, t);
  const showValidation = touched && validation !== '';
  const canSubmit = !saving && validation === '';

  const handleSubmit = useCallback(() => {
    setTouched(true);
    const next: ScriptDraft = {
      ...(initial.id ? { id: initial.id } : {}),
      name,
      command,
      symbol,
      runOnWorktreeCreate
    };
    if (saving || validateScriptDraft(next, otherNames, t) !== '') return;
    onSubmit({
      ...(initial.id ? { id: initial.id } : {}),
      name: name.trim(),
      command: command.trim(),
      symbol: symbol.trim(),
      runOnWorktreeCreate
    });
  }, [command, initial.id, name, onSubmit, otherNames, runOnWorktreeCreate, saving, symbol, t]);

  return (
    <SheetFrame
      onRequestClose={() => {
        if (!saving) onCancel();
      }}
      size="bare"
      labelledBy="script-edit-title"
      closeOnEscape={!saving}
      layerClassName="justify-center !z-[60] !bg-black/40 !px-3 !pb-0 !pt-12"
      cardClassName="settings-sheet flex w-full min-w-0 max-h-[calc(var(--app-height,100dvh)*0.9)] flex-col overflow-hidden outline-none"
    >
        <div className="sheet-handle shrink-0" aria-hidden="true" />

        <div className="mb-3 flex w-full min-w-0 shrink-0 items-start justify-between gap-3">
          <div className="min-w-0 flex-1">
            <p className="eyebrow truncate">{t.projectScriptsEyebrow}</p>
            <h2 id="script-edit-title" className="sheet-title mt-0.5">
              {mode === 'create' ? t.newScriptTitle : t.editScriptTitle}
            </h2>
          </div>
          <button
            type="button"
            onClick={onCancel}
            disabled={saving}
            aria-label={tc.close}
            title={tc.close}
            className="icon-button shrink-0 min-h-[44px] min-w-[44px]"
          >
            <XMarkIcon className="h-4 w-4" />
          </button>
        </div>

        <div className="min-h-0 w-full min-w-0 flex-1 space-y-2 overflow-y-auto overflow-x-hidden pr-0.5">
          <label htmlFor="script-edit-name" className="block text-xs font-semibold text-[var(--foreground)]">
            {t.scriptNameLabel}
          </label>
          <input
            id="script-edit-name"
            ref={nameRef}
            type="text"
            value={name}
            autoComplete="off"
            spellCheck={false}
            maxLength={NAME_MAX_LENGTH}
            onChange={(event) => setName(event.target.value)}
            onBlur={() => setTouched(true)}
            placeholder={t.scriptNamePlaceholder}
            disabled={saving}
            aria-invalid={showValidation}
            className="w-full min-h-[44px] rounded-lg border border-[var(--input-border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)] outline-none focus:border-[var(--primary)]"
          />

          <label htmlFor="script-edit-command" className="block text-xs font-semibold text-[var(--foreground)]">
            {t.scriptCommandLabel}
          </label>
          <textarea
            id="script-edit-command"
            value={command}
            rows={3}
            spellCheck={false}
            onChange={(event) => setCommand(event.target.value)}
            onBlur={() => setTouched(true)}
            placeholder={t.scriptCommandPlaceholder}
            disabled={saving}
            aria-invalid={showValidation}
            className="w-full min-h-[88px] resize-y rounded-lg border border-[var(--input-border)] bg-[var(--card)] px-2.5 py-2 font-mono text-xs leading-relaxed text-[var(--foreground)] outline-none focus:border-[var(--primary)]"
          />
          <p className="text-mc-caption text-[var(--foreground-muted)] leading-relaxed">
            {t.scriptCommandHint}
          </p>

          <label htmlFor="script-edit-symbol" className="block text-xs font-semibold text-[var(--foreground)]">
            {t.scriptSymbolLabel}
          </label>
          <input
            id="script-edit-symbol"
            type="text"
            value={symbol}
            autoComplete="off"
            spellCheck={false}
            maxLength={SYMBOL_MAX_LENGTH}
            onChange={(event) => setSymbol(event.target.value)}
            placeholder={t.scriptSymbolPlaceholder}
            disabled={saving}
            className="w-full min-h-[44px] rounded-lg border border-[var(--input-border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)] outline-none focus:border-[var(--primary)]"
          />
          <p className="text-mc-caption text-[var(--foreground-muted)] leading-relaxed">
            {t.scriptSymbolHint}
          </p>

          <label
            htmlFor="script-edit-run-on-create"
            className="flex min-h-[44px] w-full items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
          >
            <input
              id="script-edit-run-on-create"
              type="checkbox"
              checked={runOnWorktreeCreate}
              onChange={(event) => setRunOnWorktreeCreate(event.target.checked)}
              disabled={saving}
              className="h-4 w-4 shrink-0"
            />
            <span className="min-w-0 break-words">{t.runOnWorktreeCreateLabel}</span>
          </label>

          {showValidation && (
            <div className="inline-alert inline-alert--danger" role="alert">
              <div className="flex min-w-0 items-start gap-2">
                <ExclamationTriangleIcon className="mt-0.5 h-4 w-4 shrink-0 text-[var(--danger-foreground)]" />
                <span className="break-words select-text">{validation}</span>
              </div>
            </div>
          )}

          {error && (
            <div className="inline-alert inline-alert--danger" role="alert">
              <div className="flex min-w-0 items-start gap-2">
                <ExclamationTriangleIcon className="mt-0.5 h-4 w-4 shrink-0 text-[var(--danger-foreground)]" />
                <span className="break-words select-text">{error}</span>
              </div>
            </div>
          )}
        </div>

        <div className="mt-3 flex w-full min-w-0 shrink-0 items-center justify-end gap-2 border-t border-[var(--border)] pt-3">
          <button
            type="button"
            onClick={onCancel}
            disabled={saving}
            className="secondary-button min-h-[44px]"
          >
            {tc.cancel}
          </button>
          <button
            type="button"
            onClick={handleSubmit}
            disabled={!canSubmit}
            className="primary-button min-h-[44px] min-w-[88px]"
          >
            {saving ? (
              <>
                <span className="loading-spinner loading-spinner--small shrink-0" />
                <span>{t.savingDots}</span>
              </>
            ) : (
              <span>{tc.save}</span>
            )}
          </button>
        </div>
      </SheetFrame>
  );
};
