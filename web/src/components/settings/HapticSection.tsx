// 外观页里的「触感反馈」开关（W-18）：只对支持 Vibration API 的 Android 生效。
import React from 'react';
import { useMessages } from '../../i18n/LanguageProvider';
import { settingsSectionsMessages } from '../../i18n/messages/settingsSections';
import { SettingsRow, SettingsSection, SettingsSwitch } from './SettingsLayout';
import { getStoredHapticsEnabled, setStoredHapticsEnabled } from '../../services/storage';
import { haptic } from '../../utils/haptic';

// 与 settingsIndex.ts 里的搜索项 id 保持一致，搜索命中后才能滚到这里。
export const HAPTIC_SETTINGS_ITEM_ID = 'row-web-haptics';

export const HapticSection: React.FC = () => {
  const t = useMessages(settingsSectionsMessages);
  const [enabled, setEnabled] = React.useState(getStoredHapticsEnabled);

  const toggle = (next: boolean) => {
    setEnabled(next);
    setStoredHapticsEnabled(next);
    // 打开时立即给一次反馈，让用户知道手感是什么。
    if (next) haptic('light');
  };

  return (
    <SettingsSection title={t.hapticSectionTitle}>
      <SettingsRow
        itemID={HAPTIC_SETTINGS_ITEM_ID}
        title={t.hapticTitle}
        control={<SettingsSwitch checked={enabled} onChange={toggle} label={t.hapticTitle} />}
      />
    </SettingsSection>
  );
};
