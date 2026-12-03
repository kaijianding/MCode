import { useCallback, useMemo } from 'react';
import { msg } from '../i18n';
import { logicContextMessages } from '../i18n/messages/logicContext';
import type { RemoteThreadsBackgroundTaskLogResult, RemoteThreadsStopBackgroundTaskResult } from '../types/generated';
import { useRemoteCall } from './useRemoteCall';

export function useRemoteBackgroundTaskApi() {
  const { call, supportsMethod } = useRemoteCall();
  const supported = supportsMethod('threads.backgroundTaskLog') && supportsMethod('threads.stopBackgroundTask');
  const log = useCallback((threadID: string, messageID: string) => {
    if (!supportsMethod('threads.backgroundTaskLog')) return Promise.reject(new Error(msg(logicContextMessages).unsupportedBackgroundTaskLog));
    return call<RemoteThreadsBackgroundTaskLogResult>('threads.backgroundTaskLog', { threadID, messageID });
  }, [call, supportsMethod]);
  const stop = useCallback((threadID: string, messageID: string) => {
    if (!supportsMethod('threads.stopBackgroundTask')) return Promise.reject(new Error(msg(logicContextMessages).unsupportedStopBackgroundTask));
    return call<RemoteThreadsStopBackgroundTaskResult>('threads.stopBackgroundTask', { threadID, messageID });
  }, [call, supportsMethod]);
  return useMemo(() => ({ supported, log, stop }), [supported, log, stop]);
}
