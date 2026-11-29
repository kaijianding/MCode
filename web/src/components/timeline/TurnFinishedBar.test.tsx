import { renderToStaticMarkup } from 'react-dom/server';
import { TurnFinishedBar, type TurnFinishedStats } from './TurnFinishedBar';

const stats: TurnFinishedStats = {
  durationMs: 12_500,
  toolCount: 4,
  failedCount: 0,
  endedAt: '2026-11-29T13:00:00Z'
};

const markup = renderToStaticMarkup(<TurnFinishedBar stats={stats} />);
const infoMatch = markup.match(/<span\b([^>]*)><span>耗时 13 秒<\/span>/);
if (!infoMatch) {
  throw new Error(`回合完成条未渲染统计信息容器：${markup}`);
}

const classMatch = infoMatch[1].match(/\bclass="([^"]*)"/);
const classes = (classMatch?.[1] ?? '').split(/\s+/).filter(Boolean);
if (!classes.includes('min-w-0') || !classes.includes('flex-wrap')) {
  throw new Error(`回合完成条统计信息容器缺少 min-w-0 或 flex-wrap：${classes.join(' ')}`);
}
if (classes.includes('shrink-0')) {
  throw new Error(`回合完成条统计信息容器不得包含 shrink-0：${classes.join(' ')}`);
}
if (!markup.includes('工具调用 4 次') || !markup.includes('结束 ')) {
  throw new Error(`回合完成条缺少工具调用或结束时间：${markup}`);
}
if (!markup.includes('h-px min-w-4 flex-1')) {
  throw new Error(`回合完成条左侧分隔线样式异常：${markup}`);
}
