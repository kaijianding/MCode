// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:fs
import { readFileSync } from 'node:fs';

// findHighlight 在首屏入口链上；从 ThreadTimeline 做值导入会把整个时间线和 markdown 拉回首屏。
const source: string = readFileSync(new URL('./findHighlight.ts', import.meta.url), 'utf8');
const valueImports = source
  .split('\n')
  .filter((line) => /^import\s/.test(line) && !/^import\s+type\s/.test(line))
  .filter((line) => line.includes('/ThreadTimeline'));

if (valueImports.length > 0) {
  throw new Error(`findHighlight.ts 不应从 ThreadTimeline 做值导入: ${valueImports.join('; ')}`);
}
