import fc from 'fast-check';
import { activeFilterCount, filterPRs, prFilterOptions } from './prFilters';
import { threadListTargetIndex } from './threadListKeys';
import { questionShortcut } from './requestKeys';
import { CONNECTION_NOTICE_DELAY_MS, connectionNoticeText } from './connectionNotice';

function assert(condition: unknown, message: string): asserts condition {
  if (!condition) throw new Error(message);
}

// F09 / F10 / F11: PR 过滤、列表键盘导航、请求快捷键与断网横幅纯守卫不变量
fc.assert(
  fc.property(
    fc.array(
      fc.record({
        number: fc.integer({ min: 1, max: 999 }),
        title: fc.string({ maxLength: 20 }),
        author: fc.stringMatching(/^[a-z]{1,6}$/),
        baseBranch: fc.constantFrom('main', 'dev', 'release'),
        isDraft: fc.boolean(),
        labels: fc.array(fc.constantFrom('bug', 'perf', 'ui'), { maxLength: 3 }),
      }),
      { maxLength: 10 }
    ),
    fc.boolean(),
    fc.stringMatching(/^[a-z]{0,4}$/),
    (rawItems, hideDraft, authorFilter) => {
      const items = rawItems.map((it, idx) => ({
        ...it,
        id: `pr-${idx}`,
        url: `https://example.invalid/pr/${it.number}`,
        state: 'open' as const,
        headBranch: 'feat',
        updatedAt: '2026-01-01T00:00:00Z',
        mergeable: 'MERGEABLE',
        reviewDecision: '',
        additions: 0,
        deletions: 0,
      }));

      const filtered = filterPRs(items, { author: authorFilter, hideDraft });
      assert(filtered.length <= items.length, '过滤结果不能多于原集合');
      for (const f of filtered) {
        if (hideDraft) assert(!f.isDraft, 'hideDraft 开启时不得返回 draft PR');
        if (authorFilter) assert(f.author === authorFilter, 'author 过滤条件必须严格满足');
      }

      const opts = prFilterOptions(items);
      assert(new Set(opts.authors).size === opts.authors.length, 'authors 选项必须去重');
      assert(new Set(opts.labels).size === opts.labels.length, 'labels 选项必须去重');
      const count = activeFilterCount({ author: authorFilter, hideDraft }, 'open');
      assert(count >= 0 && count <= 5, '生效过滤数量必须落在 0..5');
    }
  ),
  { numRuns: 40 }
);

fc.assert(
  fc.property(
    fc.integer({ min: 0, max: 50 }),
    fc.integer({ min: -2, max: 55 }),
    fc.constantFrom('ArrowDown', 'ArrowUp', 'Home', 'End', 'Enter'),
    (count, index, key) => {
      const next = threadListTargetIndex(key, index, count);
      if (count <= 0 || index < 0 || index >= count || key === 'Enter') {
        assert(next === null, '无效输入或非导航键必须返回 null');
      } else {
        assert(next !== null && next >= 0 && next < count, '导航目标下标必须夹在 [0, count)');
      }
    }
  ),
  { numRuns: 50 }
);

fc.assert(
  fc.property(
    fc.constantFrom('1', '5', '9', '0', 'a'),
    fc.boolean(),
    fc.boolean(),
    fc.boolean(),
    fc.integer({ min: 0, max: 10 }),
    (key, mod, composing, editable, optionCount) => {
      const idx = questionShortcut(
        { key, ctrlKey: mod, metaKey: false, altKey: false },
        composing,
        editable,
        optionCount
      );
      if (mod || composing || editable || key === '0' || key === 'a') {
        assert(idx === null, '存在修饰键/输入法合成/可编辑区/非 1..9 时不得触发数字快捷键');
      } else if (idx !== null) {
        assert(idx >= 0 && idx < optionCount, '触发快捷键索引必须小于 optionCount');
      }
    }
  ),
  { numRuns: 50 }
);

fc.assert(
  fc.property(
    fc.constantFrom('connected', 'reconnecting', 'disconnected'),
    fc.boolean(),
    fc.option(fc.integer({ min: 1_700_000_000_000, max: 1_800_000_000_000 }), { nil: null }),
    fc.integer({ min: 0, max: 10_000 }),
    (state, online, since, delta) => {
      const now = (since ?? 1_700_000_000_000) + delta;
      const msgText = connectionNoticeText(state, online, since, since, now);
      if (state === 'connected' || since === null || delta < CONNECTION_NOTICE_DELAY_MS) {
        assert(msgText === null, '已连接或未超静默延迟时不得展示断网横幅');
      } else {
        assert(typeof msgText === 'string' && msgText.length > 0, '超时断线状态必须生成提示文本');
      }
    }
  ),
  { numRuns: 40 }
);
