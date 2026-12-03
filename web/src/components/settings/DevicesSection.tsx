// 设备页的「已授权设备」区块：列出本机全部已配对设备，本机置顶并标注「本机」，
// 非本机设备可撤销（二次确认）。撤销成功后重新拉取列表，宿主广播 session.devices.changed
// 时也会自动刷新。宿主没同时提供 session.devices.list / session.devices.revoke 时整块不渲染。

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  useDevicesChangeVersion,
  useRemoteDeviceApi,
  type SessionDeviceEntry
} from '../../context/remoteDeviceApi';
import { useMessages } from '../../i18n/LanguageProvider';
import { commonMessages } from '../../i18n/messages/common';
import { settingsSectionsMessages } from '../../i18n/messages/settingsSections';
import { formatRelativeTime } from '../../utils/date';
import { ConfirmDialog } from '../ConfirmDialog';
import { SettingsRow, SettingsSection } from './SettingsLayout';

// 入口中文化，与桌面端 internal/ui/settings_remote.go:391 remoteEntryLabel 保持一致。
function entryLabel(entry: SessionDeviceEntry['entry'], t: ReturnType<typeof useMessages<typeof settingsSectionsMessages['zh-Hans']>>): string {
  switch (entry) {
    case 'tls':
      return t.entryTls;
    case 'lan':
      return t.entryLan;
    case 'tailscale':
      return t.entryTailscale;
    default:
      return '';
  }
}

function deviceDisplayName(device: SessionDeviceEntry): string {
  const name = device.label?.trim();
  if (name) return name;
  return device.deviceID;
}

// 平台缺失时退回收窄的 userAgent，避免把整串 UA 塞进一行说明。
function platformText(device: SessionDeviceEntry): string {
  const platform = device.platform?.trim();
  if (platform) return platform;
  const ua = device.userAgent?.trim();
  if (!ua) return '';
  return ua.length > 40 ? `${ua.slice(0, 40)}…` : ua;
}

export const DevicesSection: React.FC = () => {
  const t = useMessages(settingsSectionsMessages);
  const tc = useMessages(commonMessages);
  const { supported, list, revoke } = useRemoteDeviceApi();
  const changeVersion = useDevicesChangeVersion(supported);

  const [devices, setDevices] = useState<SessionDeviceEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [actionError, setActionError] = useState('');
  const [busyID, setBusyID] = useState<string | null>(null);
  const [confirmID, setConfirmID] = useState<string | null>(null);
  const requestRef = useRef(0);

  const load = useCallback(async () => {
    if (!supported) return;
    const reqID = ++requestRef.current;
    setLoading(true);
    try {
      const next = await list();
      if (requestRef.current !== reqID) return;
      setDevices(next);
      setError('');
    } catch (err) {
      if (requestRef.current !== reqID) return;
      setError(err instanceof Error ? err.message : t.loadDevicesFailed);
    } finally {
      if (requestRef.current === reqID) setLoading(false);
    }
  }, [list, supported, t]);

  // 首次进入与收到 session.devices.changed 时都重新拉取
  useEffect(() => {
    void load();
  }, [load, changeVersion]);

  const orderedDevices = useMemo(() => {
    const sorted = [...devices];
    sorted.sort((a, b) => {
      if (a.current !== b.current) return a.current ? -1 : 1;
      const aPaired = Date.parse(a.pairedAt || '') || 0;
      const bPaired = Date.parse(b.pairedAt || '') || 0;
      return aPaired - bPaired;
    });
    return sorted;
  }, [devices]);

  const confirmDevice = useMemo(
    () => orderedDevices.find((device) => device.deviceID === confirmID) ?? null,
    [confirmID, orderedDevices]
  );

  const handleRevoke = useCallback(
    async (deviceID: string) => {
      if (busyID) return;
      setConfirmID(null);
      setBusyID(deviceID);
      setActionError('');
      try {
        await revoke(deviceID);
        await load();
      } catch (err) {
        setActionError(err instanceof Error ? err.message : t.revokeDeviceFailed);
      } finally {
        setBusyID(null);
      }
    },
    [busyID, load, revoke, t]
  );

  if (!supported) return null;

  return (
    <SettingsSection title={t.authorizedDevicesTitle}>
      {loading && orderedDevices.length === 0 && <SettingsRow desc={t.loadingDevices} />}

      {error && (
        <SettingsRow
          error={error}
          control={
            <button
              type="button"
              className="secondary-button settings-inline-button"
              onClick={() => void load()}
              disabled={loading}
            >
              <span>{loading ? t.refreshing : tc.retry}</span>
            </button>
          }
        />
      )}

      {actionError && <SettingsRow error={actionError} />}

      {!loading && !error && orderedDevices.length === 0 && (
        <SettingsRow desc={t.noAuthorizedDevices} />
      )}

      {orderedDevices.map((device) => {
        const name = deviceDisplayName(device);
        const platform = platformText(device);
        const entry = entryLabel(device.entry, t);
        const meta = [platform, entry, device.online ? t.online : t.offline].filter(Boolean).join(' · ');
        const pairedAt = formatRelativeTime(device.pairedAt);
        const lastSeenAt = formatRelativeTime(device.lastSeenAt);
        const access = device.lastAddress ? t.lastAccessed(device.lastAddress) : '';

        return (
          <SettingsRow
            key={device.deviceID}
            itemID={`web-device-${device.deviceID}`}
            title={
              <span className="inline-flex min-w-0 items-center gap-1.5">
                <span
                  aria-hidden="true"
                  className={`inline-block h-2 w-2 shrink-0 rounded-full ${
                    device.online ? 'bg-emerald-500' : 'bg-slate-300 dark:bg-zinc-600'
                  }`}
                />
                <span className="truncate">{name}</span>
                {device.current && (
                  <span className="shrink-0 rounded border border-[var(--border)] px-1 py-px text-mc-caption font-medium text-[var(--foreground-muted)]">
                    {t.thisDevice}
                  </span>
                )}
              </span>
            }
            desc={
              <span className="block space-y-0.5">
                {meta && <span className="block">{meta}</span>}
                <span className="block">
                  {pairedAt ? t.pairedAt(pairedAt) : t.pairedTimeUnknown}
                  {lastSeenAt ? t.lastActiveAt(lastSeenAt) : t.noRecentActivity}
                </span>
                {access && <span className="block">{access}</span>}
              </span>
            }
            control={
              device.current ? undefined : (
                <button
                  type="button"
                  className="settings-action settings-action--danger settings-inline-button"
                  onClick={() => setConfirmID(device.deviceID)}
                  disabled={busyID !== null}
                  aria-label={t.revokeDeviceAria(name)}
                >
                  <span>{busyID === device.deviceID ? t.revoking : t.revoke}</span>
                </button>
              )
            }
          />
        );
      })}

      <SettingsRow
        desc={t.devicesHint}
      />

      <ConfirmDialog
        isOpen={confirmDevice !== null}
        title={t.revokeDialogTitle}
        message={
          confirmDevice
            ? t.revokeDialogMessage(deviceDisplayName(confirmDevice))
            : ''
        }
        confirmLabel={t.revoke}
        confirmVariant="danger"
        isLoading={busyID !== null}
        onConfirm={() => {
          if (confirmDevice) void handleRevoke(confirmDevice.deviceID);
        }}
        onCancel={() => setConfirmID(null)}
      />
    </SettingsSection>
  );
};
