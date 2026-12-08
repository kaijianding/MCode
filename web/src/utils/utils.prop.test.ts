import fc from 'fast-check';
import {
  expandPastedText,
  insertPlaceholderAt,
  isLongPastedText,
  nextPastedPlaceholder,
  PASTED_TEXT_MIN_LINES,
  PASTED_TEXT_MIN_RUNES,
  pastedTextLineCount,
  prunePastedText,
} from './pastedText';
import {
  formatChangeStatsLabel,
  hasChangeStats,
  parseUnifiedDiffStats,
} from './diffStats';

function assert(condition: unknown, message: string): asserts condition {
  if (!condition) throw new Error(message);
}

// F10 / F11: 长文本粘贴折叠与占位符映射不变量
fc.assert(
  fc.property(
    fc.array(fc.string({ minLength: 1, maxLength: 12 }), { minLength: 1, maxLength: 30 }),
    fc.string({ maxLength: 20 }),
    fc.integer({ min: -5, max: 30 }),
    fc.integer({ min: -5, max: 30 }),
    (lines, draft, start, end) => {
      const payload = lines.join('\n');
      assert(pastedTextLineCount(payload) === lines.length, '行数统计必须等于换行数+1');

      const long = isLongPastedText(payload);
      if (lines.length >= PASTED_TEXT_MIN_LINES) {
        assert(long, '达到最小行数阈值的文本必须被识别为长文本');
      } else if (Array.from(payload).length < PASTED_TEXT_MIN_RUNES) {
        assert(!long, '行列与码点均未达标时不得识别为长文本');
      }

      const { label } = nextPastedPlaceholder(0, payload);
      if (!draft.includes(label)) {
        const inserted = insertPlaceholderAt(draft, start, end, label);
        assert(
          inserted.caret >= 0 && inserted.caret <= inserted.text.length,
          '插入后光标偏移必须落在文本范围内'
        );
        const map = { [label]: payload, '[粘贴文本 #999 · 1 行]': 'unused' };
        const pruned = prunePastedText(inserted.text, map);
        assert(label in pruned && !('[粘贴文本 #999 · 1 行]' in pruned), 'prune 只应保留仍留在正文里的占位符');
        const expanded = expandPastedText(inserted.text, pruned);
        assert(expanded.includes(payload), '展开占位符后必须还原原始长文本');
        assert(expandPastedText(expanded, { '[unused]': 'x' }) === expanded, '无关键展开必须幂等');
      }
    }
  ),
  { numRuns: 50 }
);

// F02 / F10: Unified Diff 统计不变量
fc.assert(
  fc.property(
    fc.array(
      fc.record({
        file: fc.stringMatching(/^[a-z]{1,6}\.ts$/),
        adds: fc.array(fc.stringMatching(/^[a-z0-9 ]{0,12}$/), { maxLength: 5 }),
        dels: fc.array(fc.stringMatching(/^[a-z0-9 ]{0,12}$/), { maxLength: 5 }),
      }),
      { minLength: 0, maxLength: 4 }
    ),
    (hunks) => {
      let raw = 'noise +not_counted\n-also_not_counted\n';
      let expectedAdds = 0;
      let expectedDels = 0;
      for (const h of hunks) {
        raw += `diff --git a/${h.file} b/${h.file}\n`;
        raw += `--- a/${h.file}\n+++ b/${h.file}\n`;
        raw += `@@ -1,${h.dels.length} +1,${h.adds.length} @@\n`;
        for (const a of h.adds) {
          raw += `+${a}\n`;
          expectedAdds += 1;
        }
        for (const d of h.dels) {
          raw += `-${d}\n`;
          expectedDels += 1;
        }
        raw += `\\ No newline at end of file\n`;
      }

      const stats = parseUnifiedDiffStats(raw);
      assert(stats.files === hunks.length, 'files 数量必须精确匹配 diff --git 头次数');
      assert(stats.additions === expectedAdds, 'additions 不得受 +++ 或头部噪声污染');
      assert(stats.deletions === expectedDels, 'deletions 不得受 --- 或头部噪声污染');
      assert(hasChangeStats(stats) === (hunks.length > 0), 'hasChangeStats 与 files > 0 一致');
      const label = formatChangeStatsLabel(stats);
      assert((label === '') === (stats.files <= 0), '空 diff 统计标签必为空串');
    }
  ),
  { numRuns: 50 }
);
