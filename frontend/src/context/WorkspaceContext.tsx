"use client";

import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { generateSessionId } from "@/lib/format";
import {
  readSavedSessions,
  readStoredDocuments,
  readStoredSessionId,
  readStoredUserId,
  writeSavedSessions,
  writeStoredDocuments,
  writeStoredSessionId,
  writeStoredUserId,
} from "@/lib/storage";
import type { AskFilter, IngestResult, StoredDocument } from "@/lib/types";

interface WorkspaceSnapshot {
  userId: string;
  sessionId: string;
  savedSessions: string[];
  documents: StoredDocument[];
}

const SERVER_SNAPSHOT: WorkspaceSnapshot = {
  userId: "alice",
  sessionId: "session-demo",
  savedSessions: ["session-demo"],
  documents: [],
};

const listeners = new Set<() => void>();
let cachedSnapshot: WorkspaceSnapshot | null = null;
let pendingFilter: AskFilter | null = null;

function buildClientSnapshot(): WorkspaceSnapshot {
  return {
    userId: readStoredUserId(),
    sessionId: readStoredSessionId(),
    savedSessions: readSavedSessions(),
    documents: readStoredDocuments(),
  };
}

function getClientSnapshot(): WorkspaceSnapshot {
  if (!cachedSnapshot) {
    cachedSnapshot = buildClientSnapshot();
  }
  return cachedSnapshot;
}

function emitChange(): void {
  cachedSnapshot = buildClientSnapshot();
  for (const listener of listeners) {
    listener();
  }
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  if (typeof window === "undefined") {
    return () => {
      listeners.delete(listener);
    };
  }
  const onStorage = () => {
    emitChange();
  };
  window.addEventListener("storage", onStorage);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", onStorage);
  };
}

interface WorkspaceContextValue extends WorkspaceSnapshot {
  setUserId: (nextUserId: string) => void;
  setSessionId: (nextSessionId: string) => void;
  createNewSession: () => string;
  removeSavedSession: (targetSessionId: string) => void;
  addDocument: (result: IngestResult) => void;
  removeDocument: (documentUid: string) => void;
  stageChatFilter: (filter: AskFilter | null) => void;
  consumeStagedChatFilter: () => AskFilter | null;
}

const WorkspaceContext = createContext<WorkspaceContextValue | null>(null);

export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const snapshot = useSyncExternalStore(
    subscribe,
    getClientSnapshot,
    () => SERVER_SNAPSHOT
  );

  const setUserId = useCallback((nextUserId: string) => {
    writeStoredUserId(nextUserId.trim());
    emitChange();
  }, []);

  const setSessionId = useCallback((nextSessionId: string) => {
    const trimmed = nextSessionId.trim();
    if (!trimmed) {
      return;
    }
    writeStoredSessionId(trimmed);
    const existing = readSavedSessions();
    if (!existing.includes(trimmed)) {
      writeSavedSessions([trimmed, ...existing].slice(0, 20));
    }
    emitChange();
  }, []);

  const createNewSession = useCallback(() => {
    const nextId = generateSessionId();
    writeStoredSessionId(nextId);
    const existing = readSavedSessions();
    writeSavedSessions([nextId, ...existing.filter((id) => id !== nextId)].slice(0, 20));
    emitChange();
    return nextId;
  }, []);

  const removeSavedSession = useCallback((targetSessionId: string) => {
    const existing = readSavedSessions().filter((id) => id !== targetSessionId);
    const nextList = existing.length > 0 ? existing : [generateSessionId()];
    writeSavedSessions(nextList);
    if (readStoredSessionId() === targetSessionId) {
      writeStoredSessionId(nextList[0]);
    }
    emitChange();
  }, []);

  const addDocument = useCallback((result: IngestResult) => {
    const nextDoc: StoredDocument = {
      ...result,
      uploadedAt: new Date().toISOString(),
    };
    const existing = readStoredDocuments().filter(
      (doc) => doc.documentUid !== result.documentUid
    );
    writeStoredDocuments([nextDoc, ...existing].slice(0, 50));
    emitChange();
  }, []);

  const removeDocument = useCallback((documentUid: string) => {
    const existing = readStoredDocuments().filter(
      (doc) => doc.documentUid !== documentUid
    );
    writeStoredDocuments(existing);
    emitChange();
  }, []);

  const stageChatFilter = useCallback((filter: AskFilter | null) => {
    pendingFilter = filter;
  }, []);

  const consumeStagedChatFilter = useCallback(() => {
    const value = pendingFilter;
    pendingFilter = null;
    return value;
  }, []);

  const value = useMemo<WorkspaceContextValue>(
    () => ({
      ...snapshot,
      setUserId,
      setSessionId,
      createNewSession,
      removeSavedSession,
      addDocument,
      removeDocument,
      stageChatFilter,
      consumeStagedChatFilter,
    }),
    [
      snapshot,
      setUserId,
      setSessionId,
      createNewSession,
      removeSavedSession,
      addDocument,
      removeDocument,
      stageChatFilter,
      consumeStagedChatFilter,
    ]
  );

  return (
    <WorkspaceContext.Provider value={value}>
      {children}
    </WorkspaceContext.Provider>
  );
}

export function useWorkspace(): WorkspaceContextValue {
  const ctx = useContext(WorkspaceContext);
  if (!ctx) {
    throw new Error("useWorkspace must be used within WorkspaceProvider");
  }
  return ctx;
}
