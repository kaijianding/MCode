// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:assert
import assert from 'node:assert/strict';
import { actionErrorMessage } from './taskActionError';
import { componentsMessages } from '../i18n/messages/components';

const zh = componentsMessages['zh-Hans'];
const en = componentsMessages.en;

// 1. 英文超时消息应套上对应前缀
{
  const raw = 'Connection timed out and request cancelled; status unconfirmed, refresh Board to check.';
  assert.equal(actionErrorMessage(new Error(raw), en), en.statusPendingConfirm(raw));
  assert.equal(actionErrorMessage(new Error(raw), zh), zh.statusPendingConfirm(raw));
  // 大小写不敏感
  const upper = 'Status Unconfirmed: please refresh.';
  assert.equal(actionErrorMessage(new Error(upper), en), en.statusPendingConfirm(upper));
}

// 2. 中文超时消息应套上对应前缀
{
  const raw = '连接已断开，请求已取消；状态待确认，请刷新看板确认。';
  assert.equal(actionErrorMessage(new Error(raw), zh), zh.statusPendingConfirm(raw));
  assert.equal(actionErrorMessage(new Error(raw), en), en.statusPendingConfirm(raw));
}

// 3. 英文版本冲突消息应套上对应前缀
{
  const raw = 'Version conflict: expected revision does not match current revision';
  assert.equal(actionErrorMessage(new Error(raw), en), en.versionConflict(raw));
  assert.equal(actionErrorMessage(new Error(raw), zh), zh.versionConflict(raw));
  const lower = 'version conflict: stale revision';
  assert.equal(actionErrorMessage(new Error(lower), en), en.versionConflict(lower));
}

// 4. 中文版本冲突消息应套上对应前缀
{
  const raw = '版本冲突：任务已被修改';
  assert.equal(actionErrorMessage(new Error(raw), zh), zh.versionConflict(raw));
}

// 5. 无关消息原样返回；非 Error 返回默认失败文案
{
  assert.equal(actionErrorMessage(new Error('Permission denied'), en), 'Permission denied');
  assert.equal(actionErrorMessage(new Error('网络不可用'), zh), '网络不可用');
  assert.equal(actionErrorMessage('unexpected string', en), en.actionFailed);
  assert.equal(actionErrorMessage(null, zh), zh.actionFailed);
}
