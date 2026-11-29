// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:fs
import { readdirSync, readFileSync } from 'node:fs';
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:path
import path from 'node:path';
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:url
import { fileURLToPath } from 'node:url';

interface Violation {
  file: string;
  line: number;
  lineText: string;
}

const srcDir = fileURLToPath(new URL('.', import.meta.url));
const webDir = path.resolve(srcDir, '..');

const TAILWIND_OVERFLOW_Y_RE = /(?<![A-Za-z0-9_-])overflow-y-(?:auto|scroll)(?![A-Za-z0-9_-])/g;
const TAILWIND_OVERFLOW_X_RE = /(?<![A-Za-z0-9_-])overflow-x-(?:hidden|clip|auto)(?![A-Za-z0-9_-])/;
const CSS_OVERFLOW_Y_PATTERN = '(?:^|[;{\\s])overflow-y\\s*:\\s*(?:auto|scroll)\\b';
const CSS_OVERFLOW_Y_TEST_RE = new RegExp(CSS_OVERFLOW_Y_PATTERN, 'i');
const CSS_OVERFLOW_X_RE = /(?:^|[;{\s])overflow-x\s*:/i;

function collectSourceFiles(dir: string): string[] {
  const files: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true }) as Array<{ name: string; isDirectory(): boolean; isFile(): boolean }>) {
    if (entry.name === 'node_modules') continue;
    const fullPath = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      files.push(...collectSourceFiles(fullPath));
    } else if (entry.isFile()) {
      if (/\.test\.tsx?$/.test(entry.name)) continue;
      if (/\.(?:tsx?|css)$/.test(entry.name)) {
        files.push(fullPath);
      }
    }
  }
  return files.sort();
}

function lineNumberAt(text: string, offset: number): number {
  let line = 1;
  for (let i = 0; i < offset; i += 1) {
    if (text.charCodeAt(i) === 10) line += 1;
  }
  return line;
}

function findTemplateClosingBacktick(text: string, contentStart: number): number {
  let i = contentStart;
  while (i < text.length) {
    const ch = text[i];
    if (ch === '\\') {
      i += 2;
      continue;
    }
    if (ch === '`') {
      return i;
    }
    if (ch === '$' && text[i + 1] === '{') {
      i = skipBalancedBraces(text, i + 2);
      continue;
    }
    i += 1;
  }
  return -1;
}

function skipBalancedBraces(text: string, start: number): number {
  let depth = 1;
  let i = start;
  while (i < text.length && depth > 0) {
    const ch = text[i];
    if (ch === "'" || ch === '"') {
      i = skipQuoted(text, i + 1, ch);
      continue;
    }
    if (ch === '`') {
      const end = findTemplateClosingBacktick(text, i + 1);
      i = end < 0 ? text.length : end + 1;
      continue;
    }
    if (ch === '/' && text[i + 1] === '/') {
      const nl = text.indexOf('\n', i + 2);
      i = nl < 0 ? text.length : nl + 1;
      continue;
    }
    if (ch === '/' && text[i + 1] === '*') {
      const end = text.indexOf('*/', i + 2);
      i = end < 0 ? text.length : end + 2;
      continue;
    }
    if (ch === '{') depth += 1;
    else if (ch === '}') depth -= 1;
    i += 1;
  }
  return i;
}

function skipQuoted(text: string, start: number, quote: string): number {
  let i = start;
  while (i < text.length) {
    const ch = text[i];
    if (ch === '\\') {
      i += 2;
      continue;
    }
    if (ch === quote) return i + 1;
    i += 1;
  }
  return text.length;
}

function findEnclosingStringSpan(text: string, matchIndex: number): { start: number; end: number } | null {
  const lineStart = text.lastIndexOf('\n', matchIndex - 1) + 1;

  // 先在当前行前缀里判断引号/模板字符串状态，避免被 JSX 正文里的撇号干扰
  let activeQuote: "'" | '"' | '`' | null = null;
  let openIndex = -1;
  let i = lineStart;
  while (i < matchIndex) {
    const ch = text[i];
    if (activeQuote) {
      if (ch === '\\') {
        i += 2;
        continue;
      }
      if (ch === activeQuote) {
        activeQuote = null;
        openIndex = -1;
        i += 1;
        continue;
      }
      if (activeQuote === '`' && ch === '$' && text[i + 1] === '{') {
        const afterExpr = skipBalancedBraces(text, i + 2);
        if (afterExpr > matchIndex) {
          // 命中位置位于 ${...} 内部，重新以表达式内起点判断
          activeQuote = null;
          openIndex = -1;
          i += 2;
          continue;
        }
        i = afterExpr;
        continue;
      }
      i += 1;
      continue;
    }

    if (ch === '/' && text[i + 1] === '/') {
      return null;
    }
    if (ch === '/' && text[i + 1] === '*') {
      const closeComment = text.indexOf('*/', i + 2);
      if (closeComment < 0 || closeComment >= matchIndex) return null;
      i = closeComment + 2;
      continue;
    }
    if (ch === "'" || ch === '"' || ch === '`') {
      activeQuote = ch;
      openIndex = i;
    }
    i += 1;
  }

  // 若同行未找到打开引号，向上回溯多行模板字面量或块注释
  if (!activeQuote) {
    const lastBlockOpen = text.lastIndexOf('/*', matchIndex);
    if (lastBlockOpen >= 0) {
      const lastBlockClose = text.indexOf('*/', lastBlockOpen + 2);
      if (lastBlockClose < 0 || lastBlockClose >= matchIndex) {
        return null;
      }
    }

    for (let j = lineStart - 1; j >= 0; j -= 1) {
      if (text[j] === '`') {
        let backslashes = 0;
        for (let k = j - 1; k >= 0 && text[k] === '\\'; k -= 1) backslashes += 1;
        if (backslashes % 2 === 1) continue;
        const end = findTemplateClosingBacktick(text, j + 1);
        if (end > matchIndex) {
          return { start: j + 1, end };
        }
        break;
      }
    }
    return null;
  }

  if (activeQuote === '`') {
    const end = findTemplateClosingBacktick(text, openIndex + 1);
    return end < 0 ? null : { start: openIndex + 1, end };
  }

  const closeIndex = skipQuoted(text, openIndex + 1, activeQuote) - 1;
  if (closeIndex < openIndex || text[closeIndex] !== activeQuote) return null;
  return { start: openIndex + 1, end: closeIndex };
}

function scanTsFile(relPath: string, content: string): Violation[] {
  const lines = content.split(/\r?\n/);
  const violations: Violation[] = [];
  const seenOffsets = new Set<number>();

  TAILWIND_OVERFLOW_Y_RE.lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = TAILWIND_OVERFLOW_Y_RE.exec(content)) !== null) {
    const span = findEnclosingStringSpan(content, match.index);
    if (!span) continue;
    const literalText = content.slice(span.start, span.end);
    if (TAILWIND_OVERFLOW_X_RE.test(literalText)) continue;

    const line = lineNumberAt(content, match.index);
    if (seenOffsets.has(line)) continue;
    seenOffsets.add(line);
    violations.push({
      file: relPath,
      line,
      lineText: (lines[line - 1] ?? '').trim()
    });
  }
  return violations;
}

function stripCssCommentsPreserveLines(css: string): string {
  let out = '';
  let i = 0;
  let inQuote: "'" | '"' | null = null;
  while (i < css.length) {
    const ch = css[i];
    if (inQuote) {
      out += ch;
      if (ch === '\\' && i + 1 < css.length) {
        out += css[i + 1];
        i += 2;
        continue;
      }
      if (ch === inQuote) inQuote = null;
      i += 1;
      continue;
    }
    if (ch === "'" || ch === '"') {
      inQuote = ch;
      out += ch;
      i += 1;
      continue;
    }
    if (ch === '/' && css[i + 1] === '*') {
      const end = css.indexOf('*/', i + 2);
      const stop = end < 0 ? css.length : end + 2;
      for (let k = i; k < stop; k += 1) {
        out += css[k] === '\n' ? '\n' : ' ';
      }
      i = stop;
      continue;
    }
    out += ch;
    i += 1;
  }
  return out;
}

function scanCssFile(relPath: string, rawContent: string): Violation[] {
  const lines = rawContent.split(/\r?\n/);
  const content = stripCssCommentsPreserveLines(rawContent);
  const violations: Violation[] = [];

  interface BlockFrame {
    chunks: Array<{ startOffset: number; text: string }>;
    chunkStart: number;
  }

  const stack: BlockFrame[] = [];
  let inQuote: "'" | '"' | null = null;

  for (let i = 0; i < content.length; i += 1) {
    const ch = content[i];
    if (inQuote) {
      if (ch === '\\') {
        i += 1;
        continue;
      }
      if (ch === inQuote) inQuote = null;
      continue;
    }
    if (ch === "'" || ch === '"') {
      inQuote = ch;
      continue;
    }
    if (ch === '{') {
      if (stack.length > 0) {
        const parent = stack[stack.length - 1];
        parent.chunks.push({
          startOffset: parent.chunkStart,
          text: content.slice(parent.chunkStart, i)
        });
      }
      stack.push({ chunks: [], chunkStart: i + 1 });
      continue;
    }
    if (ch === '}' && stack.length > 0) {
      const frame = stack.pop()!;
      frame.chunks.push({
        startOffset: frame.chunkStart,
        text: content.slice(frame.chunkStart, i)
      });
      if (stack.length > 0) {
        stack[stack.length - 1].chunkStart = i + 1;
      }

      const directBody = frame.chunks.map((chunk) => chunk.text).join(' ');
      if (!CSS_OVERFLOW_Y_TEST_RE.test(directBody)) continue;
      if (CSS_OVERFLOW_X_RE.test(directBody)) continue;

      const cssOverflowYGlobalRe = new RegExp(CSS_OVERFLOW_Y_PATTERN, 'gi');
      for (const chunk of frame.chunks) {
        cssOverflowYGlobalRe.lastIndex = 0;
        let match: RegExpExecArray | null;
        while ((match = cssOverflowYGlobalRe.exec(chunk.text)) !== null) {
          const matchOffset = chunk.startOffset + match.index;
          const line = lineNumberAt(rawContent, matchOffset);
          violations.push({
            file: relPath,
            line,
            lineText: (lines[line - 1] ?? '').trim()
          });
        }
      }
    }
  }

  return violations;
}

const files = collectSourceFiles(srcDir);
const violations: Violation[] = [];

for (const file of files) {
  const relPath = path.relative(webDir, file).split(path.sep).join('/');
  const content = readFileSync(file, 'utf8');
  if (file.endsWith('.css')) {
    violations.push(...scanCssFile(relPath, content));
  } else {
    violations.push(...scanTsFile(relPath, content));
  }
}

if (violations.length > 0) {
  const details = violations.map((v) => `  ${v.file}:${v.line}: ${v.lineText}`).join('\n');
  throw new Error(
    `发现 ${violations.length} 处竖向滚动容器未显式声明 overflow-x：\n${details}\n` +
      '竖向滚动容器必须显式声明 overflow-x（默认用 overflow-x-hidden；确需横向滚动写 overflow-x-auto），否则长内容会把页面撑出横向滚动。'
  );
}
