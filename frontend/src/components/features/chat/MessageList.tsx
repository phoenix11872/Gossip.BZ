"use client";

import { useEffect, useRef } from "react";
import { MessageSquareText, Sparkles } from "lucide-react";
import { EmptyState } from "@/components/ui/EmptyState";
import type { ChatTurn } from "@/lib/types";
import { MessageBubble } from "./MessageBubble";

const SAMPLE_PROMPTS = [
  "How do we prevent thundering herd failures?",
  "How does vector indexing work in sample.md?",
  "What cache eviction strategies should I consider?",
];

interface MessageListProps {
  turns: ChatTurn[];
  onPickPrompt: (prompt: string) => void;
}

export function MessageList({ turns, onPickPrompt }: MessageListProps) {
  const bottomRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [turns.length]);

  if (turns.length === 0) {
    return (
      <EmptyState
        icon={<MessageSquareText className="h-5 w-5" />}
        title="Start a Hybrid RAG Conversation"
        description="Ask a question across your ingested documents. Inspect semantic cache hits, automatic natural-language filters, memory boosts, query rewrites, and source chunk citations on every turn."
        action={
          <div className="flex flex-wrap justify-center gap-2">
            {SAMPLE_PROMPTS.map((prompt) => (
              <button
                key={prompt}
                type="button"
                onClick={() => onPickPrompt(prompt)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-1.5 text-xs text-zinc-300 transition-colors hover:border-indigo-500/40 hover:bg-zinc-800 hover:text-zinc-100"
              >
                <Sparkles className="h-3 w-3 text-indigo-400" />
                {prompt}
              </button>
            ))}
          </div>
        }
      />
    );
  }

  return (
    <div className="space-y-4">
      {turns.map((turn) => (
        <MessageBubble key={turn.id} turn={turn} />
      ))}
      <div ref={bottomRef} />
    </div>
  );
}
