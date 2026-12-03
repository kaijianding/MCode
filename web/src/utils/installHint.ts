import { msg } from '../i18n';
import { logicUtilsMessages } from '../i18n/messages/logicUtils';

// 「添加到主屏幕」提示的环境判定与文案，首页卡片与设置页共用。
export interface InstallEnvironment {
  /** 是否 HTTPS（安全上下文）。 */
  secure: boolean;
  /** 是否已从主屏幕打开。 */
  standalone: boolean;
  /** 是否 iOS（含 iPad 桌面模式）。 */
  ios: boolean;
}

export function getInstallEnvironment(): InstallEnvironment {
  const secure = typeof window !== 'undefined' ? window.isSecureContext : true;
  const standalone = typeof window !== 'undefined' && Boolean(
    (typeof window.matchMedia === 'function' && window.matchMedia('(display-mode: standalone)').matches) ||
    (navigator as Navigator & { standalone?: boolean }).standalone === true
  );
  const ios = typeof navigator !== 'undefined' && (
    /iPad|iPhone|iPod/.test(navigator.userAgent) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  );

  return { secure, standalone, ios };
}

export function installHintText(env: InstallEnvironment): { title: string; body: string } {
  const m = msg(logicUtilsMessages);
  const title = !env.secure ? m.installHintInsecureTitle : m.installHintTitle;
  const body = !env.secure
    ? m.installHintInsecureBody
    : env.ios
    ? m.installHintIosBody
    : m.installHintOtherBody;

  return { title, body };
}
