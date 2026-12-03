// 转发到新会话确认弹窗：把整段对话上下文带入一个新会话

import React, { useCallback, useImperativeHandle } from 'react';
import { useMessages } from '../../i18n/LanguageProvider';
import { commonMessages } from '../../i18n/messages/common';
import { threadMessages } from '../../i18n/messages/thread';
import type { ThreadMenuPageHandle } from './menu/menuPages';

export interface ForwardConfirmDialogProps {
  isForwarding: boolean;
  shareActionsBlocked: boolean;
  forwardError: string | null;
  setForwardConfirmOpen: React.Dispatch<React.SetStateAction<boolean>>;
  setForwardError: React.Dispatch<React.SetStateAction<string | null>>;
  handleConfirmForward: () => Promise<void>;
}

export interface ForwardConfirmBodyProps extends ForwardConfirmDialogProps {
  /** 取消或外壳关闭后的收尾（栈内即出栈，兼容壳即关弹窗） */
  onClose: () => void;
}

/** 内容体：不含遮罩与标题栏；提交中拦截关闭。 */
export const ForwardConfirmBody = React.forwardRef<ThreadMenuPageHandle, ForwardConfirmBodyProps>(
  function ForwardConfirmBody(
    {
      isForwarding,
      shareActionsBlocked,
      forwardError,
      setForwardConfirmOpen,
      setForwardError,
      handleConfirmForward,
      onClose
    },
    ref
  ) {
    const t = useMessages(threadMessages);
    const c = useMessages(commonMessages);
    const requestClose = useCallback(() => (isForwarding ? false : true), [isForwarding]);

    useImperativeHandle(ref, () => ({ requestClose }), [requestClose]);

    const handleCancel = useCallback(() => {
      if (!requestClose()) return;
      setForwardConfirmOpen(false);
      setForwardError(null);
      onClose();
    }, [onClose, requestClose, setForwardConfirmOpen, setForwardError]);

    return (
      <div className="flex flex-col flex-1 min-h-0 min-w-0">
        <div className="space-y-2">
          <p className="text-xs text-[var(--foreground-muted)]">
            {t.forwardConfirmDesc}
          </p>
        </div>
        {forwardError && (
          <p className="mt-3 text-xs text-[var(--danger-foreground)]" role="alert">
            {forwardError}
          </p>
        )}
        <div className="mt-5 flex gap-2">
          <button
            type="button"
            onClick={() => void handleConfirmForward()}
            disabled={isForwarding || shareActionsBlocked}
            className="flex-1 min-h-[44px] rounded-xl bg-[var(--primary)] text-white text-xs font-semibold disabled:opacity-40 transition active:scale-95"
          >
            {isForwarding ? t.forwarding : t.forward}
          </button>
          <button
            type="button"
            onClick={handleCancel}
            disabled={isForwarding}
            className="min-h-[44px] px-4 rounded-xl border border-[var(--border)] text-xs text-[var(--foreground-muted)] hover:bg-[var(--user-bubble)] transition active:scale-95"
          >
            {c.cancel}
          </button>
        </div>
      </div>
    );
  }
);

