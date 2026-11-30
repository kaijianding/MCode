import React from 'react';
import { splitPlanDetails } from '../utils/planDetails';
import { MarkdownView, type MarkdownHighlight } from './MarkdownView';

export interface PlanMarkdownProps {
  text: string;
  highlight?: MarkdownHighlight;
}

export const PlanMarkdown: React.FC<PlanMarkdownProps> = ({ text, highlight }) => {
  const { summary, details } = React.useMemo(() => splitPlanDetails(text), [text]);
  if (!details) {
    return <MarkdownView text={text} highlight={highlight} />;
  }
  return (
    <div className="space-y-3">
      {summary && <MarkdownView text={summary} highlight={highlight} />}
      <details className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-3.5 text-[var(--foreground)]">
        <summary className="cursor-pointer font-semibold">执行细节</summary>
        <div className="mt-3">
          <MarkdownView text={details} highlight={highlight} />
        </div>
      </details>
    </div>
  );
};
