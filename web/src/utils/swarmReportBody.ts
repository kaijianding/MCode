// 汇报正文里的字段行按界面语言重写：后端现在固定生成英文字段名与取值，历史汇报里是中文；
// 两种写法都认，显示时统一换成当前语言（与桌面端 internal/ui/swarm.go 的字段解析一致）。

import type { swarmMessages } from '../i18n/messages/swarm';

type SwarmLabels = (typeof swarmMessages)['zh-Hans'];

/** 现在生成的英文值与历史中文值 → 取值文案 */
const MERGE_VALUES: Array<[RegExp, (t: SwarmLabels) => string]> = [
  [/^(?:abandoned|已放弃合并)$/, (t) => t.reportMergeAbandoned],
  [/^(?:failed|失败)$/, (t) => t.reportMergeFailed],
  [/^(?:review rejected|审查未通过)$/, (t) => t.reportMergeReviewRejected],
  [/^(?:pending review|待审查)$/, (t) => t.reportMergePendingReview],
  [/^(?:conflicts|有冲突)$/, (t) => t.reportMergeConflicts],
  [/^(?:merged \(review passed\)|已合入（审查通过）)$/, (t) => t.reportMergeMergedReviewed],
  [/^(?:merged|已合入)$/, (t) => t.reportMergeMerged],
  [/^(?:not merged|未合并)$/, (t) => t.reportMergeNotMerged]
];

const CREDIBILITY_EN =
  /^cited (\d+)\/(\d+) verified(?:, unverifiable: (.+?))?(?:, (read record unavailable|reads consistent)|, cited without reading: (.+))?$/;
const CREDIBILITY_CN =
  /^引用 (\d+)\/(\d+) 核实(?:，不可核实：(.+?))?(?:，(读取记录不可用|读取一致)|，未读却引用：(.+))?$/;

function mergeValue(value: string, t: SwarmLabels): string {
  const hit = MERGE_VALUES.find(([re]) => re.test(value));
  return hit ? hit[1](t) : value;
}

/** 可信度摘要：认不出的文字原样返回 */
export function localizeCredibility(value: string, t: SwarmLabels): string {
  const m = CREDIBILITY_EN.exec(value) ?? CREDIBILITY_CN.exec(value);
  if (!m) return value;
  const parts = [t.reportCredCited(m[1], m[2])];
  if (m[3]) parts.push(t.reportCredUnverified(m[3]));
  if (m[4]) {
    parts.push(/^(?:read record unavailable|读取记录不可用)$/.test(m[4]) ? t.reportCredReadUnavailable : t.reportCredReadConsistent);
  }
  if (m[5]) parts.push(t.reportCredNotRead(m[5]));
  return parts.join(t.reportListSep);
}

function localizeTier(value: string, t: SwarmLabels): string {
  let rest = value;
  let direct = false;
  for (const re of [/ ?· ?user-chosen model/, / ?· ?用户指定模型/, /user-chosen model/, /用户指定模型/]) {
    if (re.test(rest)) {
      direct = true;
      rest = rest.replace(re, '');
    }
  }
  const split = /^(.*?) ?· ?(?:model|模型)[：:] ?(.*)$/.exec(rest);
  const tier = (split ? split[1] : rest).trim();
  const model = split ? split[2].trim() : '';
  return (
    tier +
    (model ? ` · ${t.reportFieldModel}${t.reportFieldSep}${model}` : '') +
    (direct ? ` · ${t.reportDirectModel}` : '')
  );
}

/** 单个字段：字段名（英文或中文）、取文案的函数、取值转换 */
const FIELDS: Array<{
  re: RegExp;
  label: (t: SwarmLabels) => string;
  value?: (value: string, t: SwarmLabels) => string;
}> = [
  { re: /^- (?:Merge|合并结果)[：:] ?(.*)$/, label: (t) => t.reportFieldMerge, value: mergeValue },
  { re: /^- (?:Finalized by user|用户已定稿)[：:] ?(.*)$/, label: (t) => t.reportFieldFinalizedByUser },
  { re: /^- (?:Review|审查)[：:] ?(.*)$/, label: (t) => t.reportFieldReview },
  { re: /^- (?:Review concern|审查疑点)[：:] ?(.*)$/, label: (t) => t.reportFieldReviewConcern },
  { re: /^- (?:Review comment|审查意见)[：:] ?(.*)$/, label: (t) => t.reportFieldReviewComment },
  { re: /^- (?:Patch|补丁)[：:] ?(.*)$/, label: (t) => t.reportFieldPatch },
  { re: /^- (?:Tier|档位)[：:] ?(.*)$/, label: (t) => t.reportFieldTier, value: localizeTier },
  { re: /^- (?:Credibility|可信度)[：:] ?(.*)$/, label: (t) => t.reportFieldCredibility, value: localizeCredibility },
  { re: /^- (?:Out-of-scope writes|越权写入)[：:] ?(.*)$/, label: (t) => t.reportFieldViolation },
  { re: /^- (?:Hint|提示)[：:] ?(.*)$/, label: (t) => t.reportFieldHint },
  { re: /^- (?:Changed files|改动文件)[：:] ?(.*)$/, label: (t) => t.reportFieldChangedFiles },
  { re: /^- (?:Conflict files|冲突文件)[：:] ?(.*)$/, label: (t) => t.reportFieldConflictFiles },
  { re: /^- (?:Partial work|半成品)[：:] ?(.*)$/, label: (t) => t.reportFieldPartialWork },
  { re: /^- (?:Stats|统计)[：:] ?(.*)$/, label: (t) => t.reportFieldStats },
  { re: /^- (?:Failure reason|失败原因)[：:] ?(.*)$/, label: (t) => t.reportFieldFailureReason },
  { re: /^- (?:Conflict handling|冲突处理)[：:] ?(.*)$/, label: (t) => t.reportFieldConflictHandling },
  { re: /^- (?:Patch not merged, redo needed|补丁未合入，需要重做)[：:] ?(.*)$/, label: (t) => t.reportFieldPatchRedoNeeded },
  { re: /^- (?:Patch changed files|补丁改动文件)[：:] ?(.*)$/, label: (t) => t.reportFieldPatchChangedFiles },
  { re: /^- (?:Patch conflicting or dirty paths|补丁冲突或脏路径)[：:] ?(.*)$/, label: (t) => t.reportFieldPatchBlockedPaths },
  { re: /^- (?:Patch failure reason|补丁失败原因)[：:] ?(.*)$/, label: (t) => t.reportFieldPatchFailureReason },
  { re: /^- (?:Patch guidance|补丁处理指引)[：:] ?(.*)$/, label: (t) => t.reportFieldPatchGuidance },
  { re: /^- (?:Rerun acceptance|重跑验收)[：:] ?(.*)$/, label: (t) => t.reportFieldRerunAcceptance },
  { re: /^- (?:Design files|设计稿)[：:] ?(.*)$/, label: (t) => t.reportFieldDesignFiles },
  { re: /^- ID[：:] ?(.*)$/, label: (t) => t.reportFieldID }
];
const SUMMARY_LINE = /^- (?:Summary|汇报总结)[：:] ?(.*)$/;

/**
 * 把汇报段正文里的字段行与「结论」「详情」标题换成当前界面语言；总结开始后只换这两个标题，
 * 其余内容（含总结里的列表）与不认识的行原样保留。
 */
export function localizeSwarmReportBody(body: string, t: SwarmLabels): string {
  const lines = body.split('\n');
  let inSummary = false;
  for (let i = 0; i < lines.length; i += 1) {
    const trimmed = lines[i].trim();
    if (/^## (?:Conclusion|结论)$/.test(trimmed)) {
      lines[i] = `## ${t.reportConclusionHeading}`;
      continue;
    }
    if (/^## (?:Details|详情)$/.test(trimmed)) {
      lines[i] = `## ${t.reportDetailsHeading}`;
      continue;
    }
    if (inSummary) continue;
    const summary = SUMMARY_LINE.exec(trimmed);
    if (summary) {
      const first = summary[1].trim();
      let rest = summary[1];
      if (/^## (?:Conclusion|结论)$/.test(first)) {
        rest = `## ${t.reportConclusionHeading}`;
      } else if (/^(?:no report content\.|无汇报内容。)$/.test(first)) {
        rest = t.reportNoContent;
      }
      lines[i] = `- ${t.reportFieldSummary}${t.reportFieldSep}${rest}`;
      inSummary = true;
      continue;
    }
    for (const field of FIELDS) {
      const m = field.re.exec(trimmed);
      if (!m) continue;
      lines[i] = `- ${field.label(t)}${t.reportFieldSep}${field.value ? field.value(m[1].trim(), t) : m[1]}`;
      break;
    }
  }
  return lines.join('\n');
}
