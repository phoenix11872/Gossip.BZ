"use client";

import { useState } from "react";
import {
  AlertTriangle,
  Bot,
  Brain,
  ChevronDown,
  ChevronUp,
  Clock,
  Filter,
  Loader2,
  Sparkles,
  User,
  Zap,
} from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { formatLatency, formatTimestamp } from "@/lib/format";
import type { ChatTurn } from "@/lib/types";
import { SourceCard } from "./SourceCard";

interface MessageBubbleProps {
  turn: ChatTurn;
}

export function MessageBubble({ turn }: MessageBubbleProps) {
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const isUser = turn.role === "user";
  const meta = turn.meta;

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
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold text-zinc-300">
            {isUser ? "You" : "Gossip.BZ Assistant"}
          </span>
          <div className="flex flex-wrap items-center gap-1.5">
            {meta ? (
              <>
                {meta.cached ? (
                  <Badge tone="cached">
                    <Zap className="h-3 w-3" />
                    Cached
                    {typeof meta.cacheDistance === "number"
                      ? ` · d=${meta.cacheDistance.toFixed(3)}`
                      : ""}
                  </Badge>
                ) : (
                  <Badge tone="accent">RAG</Badge>
                )}
                <Badge tone="neutral">
                  <Clock className="h-3 w-3" />
                  <span className="font-mono">{formatLatency(meta.latencyMs)}</span>
                </Badge>
                {meta.conversationSummarized ? (
                  <Badge tone="info">
                    <Sparkles className="h-3 w-3" />
                    Summarized
                  </Badge>
                ) : null}
              </>
            ) : null}
            {turn.timestamp ? (
              <span className="text-[11px] text-zinc-500">
                {formatTimestamp(turn.timestamp)}
              </span>
            ) : null}
          </div>
        </div>

        {turn.pending ? (
          <div className="flex items-center gap-2 py-2 text-xs text-zinc-400">
            <Loader2 className="h-4 w-4 animate-spin text-indigo-400" />
            Running hybrid retrieval, cache lookup, and generation...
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

        {meta ? (
          <div className="space-y-2.5 border-t border-zinc-800/80 pt-2.5">
            {meta.rewrittenQuestion ? (
              <div className="rounded-lg border border-zinc-800 bg-zinc-950/60 px-3 py-2 text-xs">
                <span className="font-medium text-zinc-400">Rewritten query: </span>
                <span className="text-zinc-200">{meta.rewrittenQuestion}</span>
              </div>
            ) : null}

            {meta.cached && meta.matchedQuestion ? (
              <div className="rounded-lg border border-cyan-500/20 bg-cyan-500/5 px-3 py-2 text-xs text-cyan-200">
                <span className="font-medium text-cyan-300">Semantic cache match: </span>
                <span>{meta.matchedQuestion}</span>
              </div>
            ) : null}

            {meta.appliedFilters ? (
              <div className="flex flex-wrap items-center gap-1.5 text-xs">
                <span className="inline-flex items-center gap-1 text-[11px] font-medium text-zinc-400">
                  <Filter className="h-3 w-3" />
                  Filters:
                </span>
                {meta.appliedFilters.source ? (
                  <Badge tone="accent">{meta.appliedFilters.source}</Badge>
                ) : null}
                {meta.appliedFilters.fileName ? (
                  <Badge tone="neutral">file:{meta.appliedFilters.fileName}</Badge>
                ) : null}
                {meta.appliedFilters.documentUid ? (
                  <Badge tone="neutral">
                    uid:{meta.appliedFilters.documentUid.slice(0, 8)}
                  </Badge>
                ) : null}
                {meta.appliedFilters.sectionTerms?.map((term) => (
                  <Badge key={`sec-${term}`} tone="info">
                    sec:{term}
                  </Badge>
                ))}
                {meta.appliedFilters.memoryBoostTopics?.map((topic) => (
                  <Badge key={`boost-${topic}`} tone="ok">
                    boost:{topic}
                  </Badge>
                ))}
                {meta.appliedFilters.fallbackUnfiltered ? (
                  <Badge tone="degraded">Fallback unfiltered</Badge>
                ) : null}
              </div>
            ) : null}

            {meta.memoriesUsed && meta.memoriesUsed.length > 0 ? (
              <div className="space-y-1.5 rounded-lg border border-emerald-500/20 bg-emerald-500/5 p-2.5">
                <div className="flex items-center gap-1.5 text-[11px] font-medium text-emerald-300">
                  <Brain className="h-3.5 w-3.5" />
                  Recalled Long-Term Memories ({meta.memoriesUsed.length})
                </div>
                <ul className="space-y-1">
                  {meta.memoriesUsed.map((mem) => (
                    <li key={mem.id} className="text-xs text-zinc-300">
                      <span className="text-emerald-400">&bull;</span> {mem.text}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}

            {meta.degraded && meta.degraded.length > 0 ? (
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="inline-flex items-center gap-1 text-[11px] font-medium text-amber-300">
                  <AlertTriangle className="h-3 w-3" />
                  Degraded:
                </span>
                {meta.degraded.map((comp) => (
                  <Badge key={comp} tone="degraded">
                    {comp}
                  </Badge>
                ))}
              </div>
            ) : null}

            {meta.sources && meta.sources.length > 0 ? (
              <div>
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
                  {sourcesOpen ? "Hide" : "Inspect"} {meta.sources.length} retrieved source
                  {meta.sources.length === 1 ? "" : "s"}
                </button>
                {sourcesOpen ? (
                  <div className="mt-2.5 space-y-2">
                    {meta.sources.map((src, idx) => (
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
