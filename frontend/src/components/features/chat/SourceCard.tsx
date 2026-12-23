"use client";

import { useState } from "react";
import { ChevronDown, ChevronUp, FileText } from "lucide-react";
import type { SourceHit } from "@/lib/types";

interface SourceCardProps {
  source: SourceHit;
  rank: number;
}

export function SourceCard({ source, rank }: SourceCardProps) {
  const [expanded, setExpanded] = useState(false);

  return (
    <div className="rounded-lg border border-zinc-800/90 bg-zinc-950/70 p-3">
      <div className="flex items-center gap-1.5">
        <span className="inline-flex h-5 w-5 items-center justify-center rounded bg-indigo-500/15 font-mono text-[11px] font-semibold text-indigo-300">
          {rank}
        </span>
        <FileText className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
        <span className="truncate text-xs font-medium text-zinc-200">
          {source.fileName}
        </span>
      </div>

      {source.sectionHeading ? (
        <div className="mt-1 truncate text-[11px] text-indigo-300/90">
          {source.sectionHeading}
        </div>
      ) : null}

      <p
        className={`mt-2 whitespace-pre-wrap text-xs leading-relaxed text-zinc-300 ${
          expanded ? "" : "line-clamp-3"
        }`}
      >
        {source.text}
      </p>

      {source.text.length > 220 ? (
        <button
          type="button"
          onClick={() => setExpanded((prev) => !prev)}
          className="mt-1.5 inline-flex items-center gap-1 text-[11px] font-medium text-indigo-400 hover:text-indigo-300"
        >
          {expanded ? (
            <>
              <ChevronUp className="h-3 w-3" />
              Show less
            </>
          ) : (
            <>
              <ChevronDown className="h-3 w-3" />
              Show more
            </>
          )}
        </button>
      ) : null}
    </div>
  );
}
