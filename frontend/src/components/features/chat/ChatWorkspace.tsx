"use client";

import { useCallback, useEffect, useRef, useState, type ChangeEvent, type DragEvent } from "react";
import Link from "next/link";
import { Activity, CheckCircle2, FileText, FileUp, Trash2, UploadCloud } from "lucide-react";
import { useWorkspace } from "@/context/WorkspaceContext";
import { useAsk } from "@/hooks/useAsk";
import { useDocuments } from "@/hooks/useDocuments";
import { useSession } from "@/hooks/useSession";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { ErrorBanner } from "@/components/ui/ErrorBanner";
import { formatBytes } from "@/lib/format";
import { ChatComposer } from "./ChatComposer";
import { MessageList } from "./MessageList";
import { SessionSummaryCard } from "./SessionSummaryCard";

export function ChatWorkspace() {
  const {
    userId,
    sessionId,
    savedSessions,
    documents,
    setSessionId,
    createNewSession,
    addDocument,
    removeDocument,
  } = useWorkspace();

  const [question, setQuestion] = useState("");
  const [dragging, setDragging] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const {
    uploading,
    error: uploadError,
    lastResult: lastUpload,
    upload,
    clearError: clearUploadError,
  } = useDocuments(addDocument);

  const {
    messages: sessionMessages,
    count: sessionCount,
    ttlSeconds,
    remainingTtlSeconds,
    expiresAt,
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

  const isAskingRef = useRef(isAsking);
  useEffect(() => {
    isAskingRef.current = isAsking;
  }, [isAsking]);

  useEffect(() => {
    if (!isAskingRef.current) {
      hydrateFromSession(sessionMessages);
    }
  }, [hydrateFromSession, sessionMessages]);

  const handleSend = useCallback(() => {
    const current = question.trim();
    if (!current) {
      return;
    }
    setQuestion("");
    void send(current);
  }, [question, send]);

  const handleFileSelected = useCallback(
    async (file: File | undefined) => {
      if (!file || uploading) {
        return;
      }
      clearUploadError();
      await upload(file);
    },
    [clearUploadError, upload, uploading]
  );

  const handleInputChange = useCallback(
    (event: ChangeEvent<HTMLInputElement>) => {
      const file = event.target.files?.[0];
      event.target.value = "";
      void handleFileSelected(file);
    },
    [handleFileSelected]
  );

  const handleDrop = useCallback(
    (event: DragEvent<HTMLDivElement>) => {
      event.preventDefault();
      setDragging(false);
      const file = event.dataTransfer.files?.[0];
      void handleFileSelected(file);
    },
    [handleFileSelected]
  );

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

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-zinc-100">
            Ask Your Documents
          </h1>
          <p className="mt-1 text-xs text-zinc-400">
            Upload a Markdown or text file and ask questions about its contents.
          </p>
        </div>

        <Link
          href="/observability"
          className="inline-flex h-8 items-center justify-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-900 px-3 text-xs font-medium text-zinc-100 transition-colors hover:bg-zinc-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-400/70"
        >
          <Activity className="h-3.5 w-3.5 text-indigo-400" />
          Metrics Dashboard
        </Link>
      </div>

      {sessionError ? <ErrorBanner message={sessionError} /> : null}
      {askError ? <ErrorBanner message={askError} /> : null}

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        <div className="space-y-4 lg:col-span-4">
          <Card>
            <CardHeader
              title="Documents"
              description="Upload .md or .txt files (up to 20 MB)"
            />
            <CardContent className="space-y-3">
              {uploadError ? (
                <ErrorBanner message={uploadError} onDismiss={clearUploadError} />
              ) : null}

              <div
                onDragOver={(event) => {
                  event.preventDefault();
                  setDragging(true);
                }}
                onDragLeave={() => setDragging(false)}
                onDrop={handleDrop}
                className={`flex flex-col items-center justify-center rounded-xl border-2 border-dashed px-4 py-6 text-center transition-colors ${
                  dragging
                    ? "border-indigo-400 bg-indigo-500/10"
                    : "border-zinc-800 bg-zinc-950/60 hover:border-zinc-700"
                }`}
              >
                <UploadCloud className="h-6 w-6 text-indigo-400" />
                <p className="mt-2 text-xs font-medium text-zinc-200">
                  Drop a file here or browse
                </p>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".md,.markdown,.txt,.mdx,.rst,.csv,.json,.yaml,.yml,text/*"
                  onChange={handleInputChange}
                  className="hidden"
                />
                <Button
                  variant="secondary"
                  size="sm"
                  className="mt-3"
                  loading={uploading}
                  onClick={() => fileInputRef.current?.click()}
                >
                  <FileUp className="h-3.5 w-3.5" />
                  {uploading ? "Uploading..." : "Upload Document"}
                </Button>
              </div>

              {lastUpload ? (
                <div className="flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-200">
                  <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
                  <span className="truncate">
                    Uploaded <span className="font-medium">{lastUpload.fileName}</span>
                  </span>
                </div>
              ) : null}

              {documents.length > 0 ? (
                <div className="space-y-1.5 pt-1">
                  <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                    Uploaded ({documents.length})
                  </div>
                  <div className="max-h-40 space-y-1 overflow-y-auto pr-1">
                    {documents.map((doc) => (
                      <div
                        key={doc.documentUid}
                        className="flex items-center justify-between gap-2 rounded-lg border border-zinc-800/80 bg-zinc-950/60 px-2.5 py-1.5"
                      >
                        <span className="flex min-w-0 items-center gap-2 text-xs text-zinc-200">
                          <FileText className="h-3.5 w-3.5 shrink-0 text-indigo-400" />
                          <span className="truncate">{doc.fileName}</span>
                        </span>
                        <button
                          type="button"
                          onClick={() => removeDocument(doc.documentUid)}
                          title={`Remove ${doc.fileName} from list`}
                          aria-label={`Remove ${doc.fileName} from list`}
                          className="rounded p-1 text-zinc-500 hover:bg-zinc-800 hover:text-zinc-200"
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      </div>
                    ))}
                  </div>
                </div>
              ) : (
                <p className="text-[11px] text-zinc-500">
                  No documents uploaded in this browser yet. Max {formatBytes(20 * 1024 * 1024)}.
                </p>
              )}
            </CardContent>
          </Card>

          <SessionSummaryCard
            sessionId={sessionId}
            savedSessions={savedSessions}
            messageCount={sessionCount}
            ttlSeconds={ttlSeconds}
            remainingTtlSeconds={remainingTtlSeconds}
            expiresAt={expiresAt}
            loading={sessionLoading}
            clearing={sessionClearing}
            onSelectSession={handleSelectSession}
            onCreateSession={handleCreateSession}
            onClearSession={() => {
              void handleClearSession();
            }}
          />
        </div>

        <div className="flex flex-col space-y-4 lg:col-span-8">
          <div className="min-h-[440px] flex-1 rounded-xl border border-zinc-800/80 bg-zinc-950/60 p-4">
            <MessageList
              turns={turns}
              hasDocuments={documents.length > 0}
              onUploadClick={() => fileInputRef.current?.click()}
            />
          </div>

          <ChatComposer
            value={question}
            isAsking={isAsking}
            onChange={setQuestion}
            onSubmit={handleSend}
            onCancel={cancel}
          />
        </div>
      </div>
    </div>
  );
}
