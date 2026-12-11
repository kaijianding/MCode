// 批量整理的宿主接口与 hook：从抽屉组件拆出，让会话列表不必为它静态加载抽屉。

import { useMemo } from 'react';
import { useRemoteStatic } from '../context/RemoteContext';
import type {
  RemoteThreadsBulkArchiveParams,
  RemoteThreadsBulkArchiveResult,
  RemoteThreadsBulkMarkReadParams,
  RemoteThreadsBulkMarkReadResult,
  RemoteThreadsBulkPreviewParams,
  RemoteThreadsBulkPreviewResult,
  RemoteThreadsBulkMarkDormantParams,
  RemoteThreadsBulkMarkDormantResult,
  RemoteThreadsBulkUndoParams,
  RemoteThreadsBulkUndoResult
} from '../types/generated';

export type BulkThreadsAction = 'archive' | 'dormant' | 'markRead';

/** 批量整理依赖的宿主接口，与 McodeRpcClient 上的 threads.bulk.* 一一对应。 */
export interface BulkThreadsApi {
  previewBulkThreads: (params: RemoteThreadsBulkPreviewParams) => Promise<RemoteThreadsBulkPreviewResult>;
  archiveBulkThreads: (params: RemoteThreadsBulkArchiveParams) => Promise<RemoteThreadsBulkArchiveResult>;
  markDormantBulkThreads: (params: RemoteThreadsBulkMarkDormantParams) => Promise<RemoteThreadsBulkMarkDormantResult>;
  markBulkThreadsRead: (params: RemoteThreadsBulkMarkReadParams) => Promise<RemoteThreadsBulkMarkReadResult>;
  undoBulkThreads: (params: RemoteThreadsBulkUndoParams) => Promise<RemoteThreadsBulkUndoResult>;
}

/**
 * 批量整理依赖 RemoteContext 暴露的 threads.bulk.* 接口；
 * 宿主声明 threads.bulk.preview 能力时才视为可用。
 */
export function useBulkThreadsApi(): BulkThreadsApi | null {
  const {
    capabilities,
    previewBulkThreads,
    archiveBulkThreads,
    markDormantBulkThreads,
    markBulkThreadsRead,
    undoBulkThreads
  } = useRemoteStatic();
  return useMemo(() => {
    if (!capabilities?.methods.includes('threads.bulk.preview')) return null;
    return {
      previewBulkThreads,
      archiveBulkThreads,
      markDormantBulkThreads,
      markBulkThreadsRead,
      undoBulkThreads
    };
  }, [
    capabilities,
    previewBulkThreads,
    archiveBulkThreads,
    markDormantBulkThreads,
    markBulkThreadsRead,
    undoBulkThreads
  ]);
}
