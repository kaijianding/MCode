// 网页端中文字面量守卫：禁止在 web/src 非测试代码中新增未登记的中文字面量。
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:assert
import assert from 'node:assert/strict';
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:fs
import { readdirSync, readFileSync } from 'node:fs';
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:module
import { createRequire } from 'node:module';
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:path
import path from 'node:path';
// @ts-expect-error web/ 未安装 @types/node，测试运行时由 node 提供 node:url
import { fileURLToPath } from 'node:url';
import type * as tsTypes from 'typescript';

// 通过 createRequire 按源码位置加载 CJS 版 typescript，避免 esbuild 打包进 ESM 触发 __filename 缺失。
const localRequire = createRequire(import.meta.url);
const ts = localRequire('typescript') as typeof tsTypes;

const HAN_RE = /[\u4e00-\u9fff]/;

interface ChineseLiteralHit {
  relPath: string;
  line: number;
  value: string;
}

interface AllowlistEntry {
  relPath: string;
  value: string;
}

function allowKey(relPath: string, value: string): string {
  return JSON.stringify([relPath, value]);
}

function compareStrings(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

function isModuleSpecifier(node: tsTypes.Node): boolean {
  const parent = node.parent;
  return Boolean(
    parent &&
      (ts.isImportDeclaration(parent) || ts.isExportDeclaration(parent)) &&
      parent.moduleSpecifier === node
  );
}

function scanChineseLiteralsInSource(
  relPath: string,
  sourceText: string
): ChineseLiteralHit[] {
  const scriptKind = relPath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const sourceFile = ts.createSourceFile(
    relPath,
    sourceText,
    ts.ScriptTarget.Latest,
    true,
    scriptKind
  );
  const hits: ChineseLiteralHit[] = [];

  function visit(node: tsTypes.Node): void {
    if (isModuleSpecifier(node)) return;

    let value: string | null = null;
    if (ts.isStringLiteral(node)) {
      value = node.text;
    } else if (
      ts.isNoSubstitutionTemplateLiteral(node) ||
      ts.isTemplateHead(node) ||
      ts.isTemplateMiddle(node) ||
      ts.isTemplateTail(node)
    ) {
      value = node.text ?? node.rawText ?? '';
    } else if (ts.isJsxText(node) && !node.containsOnlyTriviaWhiteSpaces) {
      value = node.text.trim();
    }

    if (value && HAN_RE.test(value)) {
      const { line } = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile));
      hits.push({ relPath, line: line + 1, value });
    }

    ts.forEachChild(node, visit);
  }

  visit(sourceFile);
  return hits;
}

function collectTargetFiles(srcDir: string): string[] {
  const files: string[] = [];

  function walk(dir: string): void {
    const entries = readdirSync(dir, { withFileTypes: true }) as Array<{
      name: string;
      isDirectory(): boolean;
      isFile(): boolean;
    }>;
    for (const entry of entries) {
      if (entry.name === 'node_modules') continue;
      const fullPath = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(fullPath);
      } else if (
        entry.isFile() &&
        /\.(?:ts|tsx)$/.test(entry.name) &&
        !/\.test\.tsx?$/.test(entry.name)
      ) {
        const relPath = path.relative(srcDir, fullPath).split(path.sep).join('/');
        if (relPath.startsWith('i18n/messages/') || relPath === 'types/generated.ts') {
          continue;
        }
        files.push(fullPath);
      }
    }
  }

  walk(srcDir);
  return files.sort(compareStrings);
}

function loadAllowlist(filePath: string): {
  order: AllowlistEntry[];
  keys: Set<string>;
} {
  const raw = readFileSync(filePath, 'utf8');
  const order: AllowlistEntry[] = [];
  const keys = new Set<string>();
  const lines = raw.split('\n');

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i].replace(/\r$/, '');
    const trimmed = line.trim();
    if (trimmed === '' || trimmed.startsWith('#')) continue;

    const tabIdx = line.indexOf('\t');
    const relPath = tabIdx >= 0 ? line.slice(0, tabIdx) : '';
    const quoted = tabIdx >= 0 ? line.slice(tabIdx + 1) : '';
    if (tabIdx < 0 || relPath === '') {
      assert.fail(`${filePath}:${i + 1} 格式无效，期望 <相对路径>\\t<JSON字符串>: ${JSON.stringify(line)}`);
    }

    let parsed: unknown;
    try {
      parsed = JSON.parse(quoted);
    } catch (err) {
      assert.fail(`${filePath}:${i + 1} 字面量解析失败: ${err instanceof Error ? err.message : String(err)}`);
      continue;
    }
    if (typeof parsed !== 'string') {
      assert.fail(`${filePath}:${i + 1} 字面量必须是 JSON 字符串: ${JSON.stringify(line)}`);
      continue;
    }

    const value = parsed;
    const normalizedPath = relPath.split(path.sep).join('/');
    const key = allowKey(normalizedPath, value);
    if (!keys.has(key)) {
      keys.add(key);
      order.push({ relPath: normalizedPath, value });
    }
  }

  return { order, keys };
}

// 1. 扫描器自检：含中文字符串、中文 JSX 文本、中文注释、英文字符串，只检出前两项
{
  const probeSource = `
// 中文单行注释
/* 中文块注释 */
export function Probe() {
  const label = '界面文案';
  const en = 'plain english';
  return (
    <div>
      {/* 中文 JSX 注释 */}
      <span>中文标签</span>
      <span>{en}</span>
    </div>
  );
}
`;
  const probeHits = scanChineseLiteralsInSource('probe.tsx', probeSource);
  assert.deepEqual(
    probeHits.map((h) => h.value),
    ['界面文案', '中文标签'],
    `期望只检出中文字符串和中文 JSX 文本，实际=${JSON.stringify(probeHits)}`
  );

  const templateProbe = `
const a = \`无插值中文\`;
const b = \`头部\${1}english\${2}尾部\`;
`;
  const templateHits = scanChineseLiteralsInSource('template.ts', templateProbe);
  assert.deepEqual(
    templateHits.map((h) => h.value),
    ['无插值中文', '头部', '尾部'],
    `期望检出含中文的模板字符串文字段，实际=${JSON.stringify(templateHits)}`
  );
}

// 2. 扫描当前 web/src 非测试源码并与白名单比对
{
  const i18nDir = fileURLToPath(new URL('.', import.meta.url));
  const srcDir = path.resolve(i18nDir, '..');
  const allowlistPath = path.join(i18nDir, 'literal-allowlist.txt');
  const { order: allowOrder, keys: allowKeys } = loadAllowlist(allowlistPath);

  const hits: ChineseLiteralHit[] = [];
  for (const fullPath of collectTargetFiles(srcDir)) {
    const relPath = path.relative(srcDir, fullPath).split(path.sep).join('/');
    const content = readFileSync(fullPath, 'utf8');
    hits.push(...scanChineseLiteralsInSource(relPath, content));
  }

  hits.sort(
    (a, b) =>
      compareStrings(a.relPath, b.relPath) ||
      a.line - b.line ||
      compareStrings(a.value, b.value)
  );

  const seen = new Set<string>();
  const unexpected: string[] = [];
  for (const hit of hits) {
    const key = allowKey(hit.relPath, hit.value);
    seen.add(key);
    if (!allowKeys.has(key)) {
      unexpected.push(`${hit.relPath}:${hit.line} ${JSON.stringify(hit.value)}`);
    }
  }

  const stale: string[] = [];
  for (const entry of allowOrder) {
    if (!seen.has(allowKey(entry.relPath, entry.value))) {
      stale.push(`${entry.relPath}\t${JSON.stringify(entry.value)}`);
    }
  }

  const errors: string[] = [];
  if (unexpected.length > 0) {
    errors.push(
      `发现未登记的中文字面量（界面文案放进 web/src/i18n/messages；只有提示词、匹配用文字等才加白名单）：\n${unexpected.join('\n')}`
    );
  }
  if (stale.length > 0) {
    errors.push(
      `web/src/i18n/literal-allowlist.txt 中以下条目在代码里已不存在，请删除以保证白名单只减不增：\n${stale.join('\n')}`
    );
  }
  if (errors.length > 0) {
    assert.fail(errors.join('\n\n'));
  }
}
