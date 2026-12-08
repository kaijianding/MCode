import fc from 'fast-check';
import { McodeRpcClient } from './rpc';

function assert(condition: unknown, message: string): asserts condition {
  if (!condition) throw new Error(message);
}

(globalThis as any).WebSocket = { OPEN: 1 };
if (!(globalThis as any).window) {
  (globalThis as any).window = {};
}
(globalThis as any).window.addEventListener = () => {};

const baseSummary = {
  id: 'thread-1',
  projectID: 'project-1',
  title: 'Thread',
  provider: 'openai',
  model: null,
  effort: null,
  isRunning: false,
  isArchived: false,
  isPinned: false,
  isDormant: false,
  hasUnread: false,
  attention: '',
  lastActivityText: null,
  section: 'inbox',
  orderKey: 'a',
  updatedAt: '2024-01-01T00:00:00Z',
  lastStatus: null,
  hasPendingRequest: false,
};

fc.assert(
  fc.property(
    fc.integer({ min: 1, max: 1000 }),
    fc.stringMatching(/^[a-z0-9_-]{1,16}$/),
    fc.boolean(),
    fc.boolean(),
    (seq, runID, authed, throwFirst) => {
      const counts = { threads: 0, event: 0, generic: 0, survivor: 0 };
      const client = new McodeRpcClient(
        {
          onConnectionChange: () => {},
          onBoardUpdated: () => {},
          onAuthFailed: () => {},
          onCredentialsChanged: () => {},
          onThreadsChanged: () => {
            counts.threads += 1;
          },
          onRequestsChanged: () => {},
          onQueueChanged: () => {},
          onThreadEvent: () => {
            counts.event += 1;
          },
          onSwarmChanged: () => {},
        },
        null
      );

      const socket = { readyState: 1 };
      const internal = client as any;
      internal.ws = socket;
      internal.isAuthenticated = authed;
      internal.authenticatedGeneration = internal.authGeneration;

      client.onNotification('threads.event', () => {
        counts.generic += 1;
        if (throwFirst) throw new Error('listener boom');
      });
      client.onNotification('threads.event', () => {
        counts.survivor += 1;
      });

      const send = (method: string, params: unknown) =>
        internal.handleMessage({
          currentTarget: socket,
          data: JSON.stringify({ jsonrpc: '2.0', method, params }),
        });

      // 合法通知
      send('threads.event', {
        kind: 'resync',
        threadID: 'thread-1',
        runID,
        sequence: seq,
        payload: { thread: baseSummary },
      });

      if (!authed) {
        assert(
          counts.event === 0 && counts.generic === 0 && counts.survivor === 0,
          '未鉴权连接绝不应分发通知'
        );
        return;
      }

      assert(counts.generic === 1, '已注册监听器必须收到通知');
      assert(counts.survivor === 1, '前序监听器抛错不得阻塞同事件后续监听器');
      assert(counts.event === 1, '合法 threads.event 必须触发内置回调');

      // 畸形参数不触发 typed threads 回调
      send('threads.changed', { revision: 'not-a-number', threads: null });
      assert(counts.threads === 0, '非法 threads.changed payload 不应触发内置回调');
    }
  ),
  { numRuns: 40 }
);
