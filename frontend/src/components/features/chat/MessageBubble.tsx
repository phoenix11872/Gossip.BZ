"use client";

import { useState } from "react";
import {
  AlertTriangle,
  Bot,
  ChevronDown,
  ChevronUp,
  Loader2,
  User,
} from "lucide-react";
import { formatTimestamp } from "@/lib/format";
import type { ChatTurn } from "@/lib/types";
import { SourceCard } from "./SourceCard";

interface MessageBubbleProps {
  turn: ChatTurn;
}

export function MessageBubble({ turn }: MessageBubbleProps) {
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const isUser = turn.role === "user";
  const sources = turn.meta?.sources ?? [];

  return (
    <div className={`flex gap-3 ${isUser ? "justify-end" : "justify-start"}`}>
      {!isUser ? (
        <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-indigo-500/30 bg-indigo-500/15 text-indigo-300">
          <Bot className="h-4 w-4" />
        </div>
      ) : null}

      <div
        className={`max-w-3xl space-y-2.5 rounded-2xl border px-4 py-3.5 ${
          isUser
            ? "border-indigo-500/30 bg-indigo-500/10 text-zinc-100"
            : "w-full border-zinc-800/90 bg-zinc-900/80 text-zinc-100"
        }`}
      >
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs font-semibold text-zinc-300">
            {isUser ? "You" : "Assistant"}
          </span>
          {turn.timestamp ? (
            <span className="text-[11px] text-zinc-500">
              {formatTimestamp(turn.timestamp)}
            </span>
          ) : null}
        </div>

        {turn.pending ? (
          <div className="flex items-center gap-2 py-2 text-xs text-zinc-400">
            <Loader2 className="h-4 w-4 animate-spin text-indigo-400" />
            Thinking...
          </div>
        ) : turn.error ? (
          <div className="flex items-start gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 p-3 text-xs text-rose-200">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
            <span>{turn.error}</span>
          </div>
        ) : (
          <div className="whitespace-pre-wrap text-sm leading-relaxed text-zinc-100">
            {turn.content}
          </div>
        )}

        {!isUser && !turn.pending && sources.length > 0 ? (
          <div className="border-t border-zinc-800/80 pt-2.5">
            <button
              type="button"
              onClick={() => setSourcesOpen((prev) => !prev)}
              className="inline-flex items-center gap-1.5 text-xs font-medium text-indigo-300 transition-colors hover:text-indigo-200"
            >
              {sourcesOpen ? (
                <ChevronUp className="h-3.5 w-3.5" />
              ) : (
                <ChevronDown className="h-3.5 w-3.5" />
              )}
              {sourcesOpen ? "Hide" : "Sources"} ({sources.length})
            </button>
            {sourcesOpen ? (
              <div className="mt-2.5 space-y-2">
                {sources.map((src, idx) => (
                  <SourceCard
                    key={`${src.documentUid}-${src.index}-${idx}`}
                    source={src}
                    rank={idx + 1}
                  />
                ))}
              </div>
            ) : null}
          </div>
        ) : null}
      </div>

      {isUser ? (
        <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-zinc-700 bg-zinc-800 text-zinc-200">
          <User className="h-4 w-4" />
        </div>
      ) : null}
    </div>
  );
}
