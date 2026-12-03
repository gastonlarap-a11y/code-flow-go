import { useMemo, type Ref } from "react";
import { renderMarkdown } from "../../lib/markdown";

interface MarkdownPreviewProps {
  content: string;
  onScroll?: () => void;
  ref?: Ref<HTMLDivElement>;
}

export function MarkdownPreview({ content, onScroll, ref }: MarkdownPreviewProps) {
  const html = useMemo(() => renderMarkdown(content), [content]);
  return (
    <div ref={ref} onScroll={onScroll} className="h-full overflow-auto px-6 py-4">
      <div className="cf-markdown-preview mx-auto max-w-[820px]" dangerouslySetInnerHTML={{ __html: html }} />
    </div>
  );
}
