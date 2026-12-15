"use client";

import { useCallback, useEffect, useState } from "react";
import { useWorkspace } from "@/context/WorkspaceContext";
import { useAsk } from "@/hooks/useAsk";
import { useSession } from "@/hooks/useSession";
import { ErrorBanner } from "@/components/ui/ErrorBanner";
import type { AskFilter } from "@/lib/types";
import { ChatComposer } from "./ChatComposer";
import { FilterBar } from "./FilterBar";
import { MessageList } from "./MessageList";
import { SessionSummaryCard } from "./SessionSummaryCard";

const EMPTY_FILTERS: AskFilter = {
  documentUid: "",
  fileName: "",
  section: "",
};

export function ChatWorkspace() {
  const {
    userId,
    sessionId,
    savedSessions,
    documents,
    setSessionId,
    createNewSession,
    consumeStagedChatFilter,
  } = useWorkspace();

  const [question, setQuestion] = useState("");
  const [topK, setTopK] = useState(5);
  const [filters, setFilters] = useState<AskFilter>(() => {
    const staged = consumeStagedChatFilter();
    return staged ? { ...EMPTY_FILTERS, ...staged } : EMPTY_FILTERS;
  });

  const {
    summary,
    messages: sessionMessages,
    count: sessionCount,
    loading: sessionLoading,
    clearing: sessionClearing,
    error: sessionError,
    refresh: refreshSession,
    clear: clearSession,
  } = useSession(sessionId);

  const handleTurnComplete = useCallback(() => {
    void refreshSession();
  }, [refreshSession]);

  const {
    turns,
    isAsking,
    error: askError,
    send,
    cancel,
    resetTurns,
    hydrateFromSession,
  } = useAsk({
    userId,
    sessionId,
    onSessionResolved: setSessionId,
    onTurnComplete: handleTurnComplete,
  });

  useEffect(() => {
    if (!isAsking) {
      hydrateFromSession(sessionMessages);
    }
  }, [hydrateFromSession, isAsking, sessionMessages]);

  const handleSend = useCallback(() => {
    const current = question.trim();
    if (!current) {
      return;
    }
    setQuestion("");
    void send(current, { topK, filters });
  }, [filters, question, send, topK]);

  const handlePickPrompt = useCallback((prompt: string) => {
    setQuestion(prompt);
  }, []);

  const handleClearSession = useCallback(async () => {
    const ok = await clearSession();
    if (ok) {
      resetTurns();
    }
  }, [clearSession, resetTurns]);

  const handleSelectSession = useCallback(
    (nextId: string) => {
      cancel();
      setSessionId(nextId);
    },
    [cancel, setSessionId]
  );

  const handleCreateSession = useCallback(() => {
    resetTurns();
    createNewSession();
  }, [createNewSession, resetTurns]);

  const handleResetFilters = useCallback(() => {
    setFilters(EMPTY_FILTERS);
    setTopK(5);
  }, []);

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-zinc-100">
          Hybrid RAG Assistant
        </h1>
        <p className="mt-1 text-xs text-zinc-400">
          Query your indexed Markdown corpus with vector KNN, metadata pre-filtering,
          semantic caching, rolling session summarization, and long-term memory recall.
        </p>
      </div>

      {sessionError ? <ErrorBanner message={sessionError} /> : null}
      {askError ? <ErrorBanner message={askError} /> : null}

      <div className="grid grid-cols-1 gap-6 xl:grid-cols-12">
        <div className="space-y-4 xl:col-span-8">
          <FilterBar
            filters={filters}
            topK={topK}
            documents={documents}
            onFiltersChange={setFilters}
            onTopKChange={setTopK}
            onReset={handleResetFilters}
          />

          <div className="min-h-[380px] rounded-xl border border-zinc-800/80 bg-zinc-950/60 p-4">
            <MessageList turns={turns} onPickPrompt={handlePickPrompt} />
          </div>

          <ChatComposer
            value={question}
            isAsking={isAsking}
            onChange={setQuestion}
            onSubmit={handleSend}
            onCancel={cancel}
          />
        </div>

        <div className="xl:col-span-4">
          <SessionSummaryCard
            sessionId={sessionId}
            savedSessions={savedSessions}
            summary={summary}
            messageCount={sessionCount}
            loading={sessionLoading}
            clearing={sessionClearing}
            onSelectSession={handleSelectSession}
            onCreateSession={handleCreateSession}
            onRefresh={() => {
              void refreshSession();
            }}
            onClearSession={() => {
              void handleClearSession();
            }}
          />
        </div>
      </div>
    </div>
  );
}
