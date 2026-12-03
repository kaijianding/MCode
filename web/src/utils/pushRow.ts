// 设置 › 此设备 › 推送通知行的状态映射，抽成纯函数便于单独测试。
import type { PushPermission } from '../hooks/usePushSubscription';
import { msg } from '../i18n';
import { logicUtilsMessages } from '../i18n/messages/logicUtils';

export type PushRowControl = 'none' | 'enabled' | 'button';

export interface PushRowState {
  supported: boolean;
  secure: boolean;
  ios: boolean;
  standalone: boolean;
  subscribed: boolean;
  permission: PushPermission;
}

export interface PushRowView {
  desc: string;
  control: PushRowControl;
}

export const PUSH_READY_DESC = '会话等待你处理或运行结束时，在这台设备上收到通知';

export function describePushRow(state: PushRowState): PushRowView {
  const m = msg(logicUtilsMessages);
  if (!state.supported) {
    if (!state.secure) {
      return { desc: m.pushNeedsHttpsDesc, control: 'none' };
    }
    if (state.ios && !state.standalone) {
      return { desc: m.pushIosAddToHomeDesc, control: 'none' };
    }
    return { desc: m.pushUnsupportedDesc, control: 'none' };
  }

  if (state.subscribed) {
    return { desc: m.pushReadyDesc, control: 'enabled' };
  }

  if (state.permission === 'denied') {
    return {
      desc: m.pushDeniedDesc,
      control: 'none'
    };
  }

  return { desc: m.pushReadyDesc, control: 'button' };
}
