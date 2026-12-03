import { useCallback } from 'react';
import type { McodeRpcClient } from '../services/rpc';
import type { RemoteCapabilityDeclaration } from '../types/contract';
import type {
  RemoteSwarmMergeDiffResult,
  RemoteSwarmTier,
  RemoteSwarmTiersResult,
  RemoteThreadsSwarmFinalizeDesignParams
} from '../types/generated';
import type { RemoteSwarmState } from '../types/swarm';
import { msg } from '../i18n';
import { logicContextMessages } from '../i18n/messages/logicContext';

interface Ref<T> {
  current: T;
}

interface UseRemoteSwarmApiOptions {
  clientRef: Ref<McodeRpcClient | null>;
  capabilities: RemoteCapabilityDeclaration | null;
}

/**
 * 编排相关 RPC 调用：读取/开关状态、停止单个或全部子代理、清除已完成子代理。
 */
export function useRemoteSwarmApi({ clientRef, capabilities }: UseRemoteSwarmApiOptions) {
  const getThreadSwarm = useCallback(async (threadID: string): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedLoadSwarmStatus);
    const result = await client.getThreadSwarm(threadID);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmSwarmStatus);
    return result;
  }, [clientRef]);

  const setThreadSwarm = useCallback(async (params: {
    threadID: string;
    enabled: boolean;
    actionID: string;
  }): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedUpdateSwarmSettings);
    const result = await client.setThreadSwarm(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmSwarmSettings);
    return result;
  }, [clientRef]);

  const stopSwarmBee = useCallback(async (params: {
    threadID: string;
    beeThreadID: string;
    actionID: string;
  }): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedStopBee);
    const result = await client.stopSwarmBee(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmStopResult);
    return result;
  }, [clientRef]);

  const stopAllSwarmBees = useCallback(async (params: {
    threadID: string;
    actionID: string;
  }): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedStopAllBees);
    if (capabilities && !capabilities.methods.includes('threads.swarm.stopAll')) {
      throw new Error(msg(logicContextMessages).hostMissingStopAllBees);
    }
    const result = await client.stopAllSwarmBees(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmStopResult);
    return result;
  }, [capabilities, clientRef]);

  const clearFinishedSwarmBees = useCallback(async (params: {
    threadID: string;
    actionID: string;
  }): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedClearFinishedBees);
    if (capabilities && !capabilities.methods.includes('threads.swarm.clearFinished')) {
      throw new Error(msg(logicContextMessages).hostMissingClearFinishedBees);
    }
    const result = await client.clearFinishedSwarmBees(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmClearResult);
    return result;
  }, [capabilities, clientRef]);

  const getSwarmTiers = useCallback(async (): Promise<RemoteSwarmTiersResult> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedLoadBeeTiers);
    if (capabilities && !capabilities.methods.includes('swarm.tiers.get')) {
      throw new Error(msg(logicContextMessages).hostMissingBeeTiersGet);
    }
    const result = await client.getSwarmTiers();
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedReloadBeeTiers);
    return result;
  }, [capabilities, clientRef]);

  const setSwarmTiers = useCallback(async (params: {
    tiers: RemoteSwarmTier[];
    actionID: string;
  }): Promise<RemoteSwarmTiersResult> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedSaveBeeTiers);
    if (capabilities && !capabilities.methods.includes('swarm.tiers.set')) {
      throw new Error(msg(logicContextMessages).hostMissingBeeTiersSet);
    }
    const result = await client.setSwarmTiers(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmBeeTiers);
    return result;
  }, [capabilities, clientRef]);

  /** 把子代理的提问转交主线程回答；返回最新编排状态。 */
  const forwardQuestion = useCallback(async (params: {
    threadID: string;
    beeThreadID: string;
    requestID: string;
    actionID: string;
  }): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedForwardQuestion);
    if (capabilities && !capabilities.methods.includes('threads.swarm.forwardQuestion')) {
      throw new Error(msg(logicContextMessages).hostMissingForwardQuestion);
    }
    const result = await client.forwardSwarmQuestion(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmForwardQuestion);
    return result;
  }, [capabilities, clientRef]);

  /** 读取单个子代理待合并改动的 diff（只读，不动编排状态）。 */
  const getMergeDiff = useCallback(async (params: {
    threadID: string;
    beeThreadID: string;
  }): Promise<RemoteSwarmMergeDiffResult> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedLoadMergeDiff);
    if (capabilities && !capabilities.methods.includes('threads.swarm.mergeDiff')) {
      throw new Error(msg(logicContextMessages).hostMissingMergeDiff);
    }
    const result = await client.getSwarmMergeDiff(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedReloadMergeDiff);
    return result;
  }, [capabilities, clientRef]);

  /** 批准把子代理改动合入主工作副本。 */
  const approveMerge = useCallback(async (params: {
    threadID: string;
    beeThreadID: string;
    actionID: string;
  }): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedApproveMerge);
    if (capabilities && !capabilities.methods.includes('threads.swarm.approveMerge')) {
      throw new Error(msg(logicContextMessages).hostMissingApproveMerge);
    }
    const result = await client.approveSwarmMerge(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmMergeResult);
    return result;
  }, [capabilities, clientRef]);

  /** 打开会话工作区文件（如设计稿）的临时同源预览地址。 */
  const openThreadPreview = useCallback(async (threadID: string, path: string): Promise<string> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedOpenPreview);
    if (capabilities && !capabilities.methods.includes('threads.preview.open')) {
      throw new Error(msg(logicContextMessages).hostMissingOpenPreview);
    }
    const result = await client.openThreadPreview({ threadID, path });
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedReopenPreview);
    return result.url;
  }, [capabilities, clientRef]);

  /** 设计档位子代理定稿；返回最新编排状态。 */
  const finalizeDesign = useCallback(async (params: RemoteThreadsSwarmFinalizeDesignParams): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedFinalizeDesign);
    if (capabilities && !capabilities.methods.includes('threads.swarm.finalizeDesign')) {
      throw new Error(msg(logicContextMessages).hostMissingFinalizeDesign);
    }
    const result = await client.finalizeSwarmDesign(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmFinalizeResult);
    return result;
  }, [capabilities, clientRef]);

  /** 放弃子代理改动。 */
  const discardMerge = useCallback(async (params: {
    threadID: string;
    beeThreadID: string;
    actionID: string;
  }): Promise<RemoteSwarmState> => {
    const client = clientRef.current;
    if (!client) throw new Error(msg(logicContextMessages).notConnectedDiscardMerge);
    if (capabilities && !capabilities.methods.includes('threads.swarm.discardMerge')) {
      throw new Error(msg(logicContextMessages).hostMissingDiscardMerge);
    }
    const result = await client.discardSwarmMerge(params);
    if (clientRef.current !== client) throw new Error(msg(logicContextMessages).connChangedConfirmDiscardResult);
    return result;
  }, [capabilities, clientRef]);

  return {
    getThreadSwarm,
    setThreadSwarm,
    stopSwarmBee,
    stopAllSwarmBees,
    clearFinishedSwarmBees,
    getSwarmTiers,
    setSwarmTiers,
    forwardQuestion,
    openThreadPreview,
    finalizeDesign,
    getMergeDiff,
    approveMerge,
    discardMerge
  };
}
