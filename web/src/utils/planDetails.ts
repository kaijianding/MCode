// 计划执行细节拆分：独占一行的「## 执行细节」或「## Implementation details」从该行到文末默认收起，仅展示上半部分。

const PLAN_DETAILS_HEADINGS = new Set(['## 执行细节', '## Implementation details']);

/** 代码块围栏行的标记（``` 或 ~~~），不是围栏行时返回空串。 */
function fenceMarker(trimmed: string): string {
  for (const marker of ['```', '~~~']) {
    if (trimmed.startsWith(marker)) return marker;
  }
  return '';
}

export interface PlanDetailsSplit {
  summary: string;
  details: string;
}

/**
 * 将计划正文按首个围栏外的「## 执行细节」或「## Implementation details」标题行拆分为 summary 和 details。
 * 找不到该标题行时原样返回 `{ summary: plan, details: '' }`。
 */
export function splitPlanDetails(plan: string): PlanDetailsSplit {
  const normalized = plan.replace(/\r\n/g, '\n');
  const lines = normalized.split('\n');
  let fence = '';
  for (let i = 0; i < lines.length; i += 1) {
    const trimmed = lines[i].trim();
    const marker = fenceMarker(trimmed);
    if (marker) {
      if (!fence) fence = marker;
      else if (fence === marker) fence = '';
      continue;
    }
    if (fence) continue;
    if (PLAN_DETAILS_HEADINGS.has(trimmed)) {
      return {
        summary: lines.slice(0, i).join('\n').trim(),
        details: lines.slice(i + 1).join('\n').trim()
      };
    }
  }
  return { summary: plan, details: '' };
}
