// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:assert
import assert from 'node:assert/strict';
import { localizeSwarmReportBody } from './swarmReportBody';
import { swarmMessages } from '../i18n/messages/swarm';

const zh = swarmMessages['zh-Hans'];
const en = swarmMessages.en;

// 1. 中文标签下所有新增英文字段被翻译，未知行原样保留
{
  const body = [
    '- Merge: failed',
    '- Finalized by user: finalizing means start work',
    '- Review: L1 rejected (~1.2k tokens)',
    '- Review concern: main.go:12 missing error check',
    '- Review comment: please handle error',
    '- Patch: not merged, saved at /tmp/p.patch',
    '- Hint: to retry, check the failure reason',
    '- Partial work: 2 files changed (+10/-3 lines)',
    '- Failure reason: exit status 1',
    '- Conflict handling: resolve markers first',
    '- Patch not merged, redo needed: bee Aria, patch saved at /tmp/p.patch',
    '- Patch changed files: a.go, b.go',
    '- Patch conflicting or dirty paths: a.go',
    '- Patch failure reason: conflict',
    '- Patch guidance: dispatch one default-tier bee',
    '- Rerun acceptance: fix command and rerun',
    '- Design files: `design.html`',
    '- Unknown custom note: keep this untouched',
    'Free text line remains untouched'
  ].join('\n');

  const localized = localizeSwarmReportBody(body, zh);
  const expected = [
    '- 合并结果：失败',
    '- 用户已定稿：finalizing means start work',
    '- 审查：L1 rejected (~1.2k tokens)',
    '- 审查疑点：main.go:12 missing error check',
    '- 审查意见：please handle error',
    '- 补丁：not merged, saved at /tmp/p.patch',
    '- 提示：to retry, check the failure reason',
    '- 半成品：2 files changed (+10/-3 lines)',
    '- 失败原因：exit status 1',
    '- 冲突处理：resolve markers first',
    '- 补丁未合入，需要重做：bee Aria, patch saved at /tmp/p.patch',
    '- 补丁改动文件：a.go, b.go',
    '- 补丁冲突或脏路径：a.go',
    '- 补丁失败原因：conflict',
    '- 补丁处理指引：dispatch one default-tier bee',
    '- 重跑验收：fix command and rerun',
    '- 设计稿：`design.html`',
    '- Unknown custom note: keep this untouched',
    'Free text line remains untouched'
  ].join('\n');

  assert.equal(localized, expected);
}

// 2. 旧中文字段在英文标签下也能被翻译
{
  const legacyBody = [
    '- 审查：人工批准',
    '- 审查疑点：第 10 行缺少校验',
    '- 失败原因：测试失败',
    '- 提示：请先检查命令',
    '- 半成品：1 个文件',
    '- 设计稿：`a.html`'
  ].join('\n');

  assert.equal(
    localizeSwarmReportBody(legacyBody, en),
    [
      '- Review: 人工批准',
      '- Review concern: 第 10 行缺少校验',
      '- Failure reason: 测试失败',
      '- Hint: 请先检查命令',
      '- Partial work: 1 个文件',
      '- Design files: `a.html`'
    ].join('\n')
  );
}

// 3. 总结行恰好是 no report content. 时替换成 reportNoContent
{
  assert.equal(
    localizeSwarmReportBody('- Summary: no report content.', zh),
    '- 汇报总结：没有汇报内容。'
  );
  assert.equal(
    localizeSwarmReportBody('- Summary: no report content.', en),
    '- Summary: No report content.'
  );
  assert.equal(
    localizeSwarmReportBody('- 汇报总结：无汇报内容。', en),
    '- Summary: No report content.'
  );
  // 含有其它总结文本时不误替换
  assert.equal(
    localizeSwarmReportBody('- Summary: details below\nno report content.', zh),
    '- 汇报总结：details below\nno report content.'
  );
}
