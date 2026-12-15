import type { StoredDocument } from "./types";

const STORAGE_KEYS = {
  userId: "gossipbz.userId",
  sessionId: "gossipbz.sessionId",
  savedSessions: "gossipbz.savedSessions",
  documents: "gossipbz.documents",
} as const;

function canUseStorage(): boolean {
  return typeof window !== "undefined" && typeof window.localStorage !== "undefined";
}

function readJson<T>(key: string, fallback: T): T {
  if (!canUseStorage()) {
    return fallback;
  }
  try {
    const raw = window.localStorage.getItem(key);
    if (!raw) {
      return fallback;
    }
    return JSON.parse(raw) as T;
  } catch {
    return fallback;
  }
}

function writeJson<T>(key: string, value: T): void {
  if (!canUseStorage()) {
    return;
  }
  try {
    window.localStorage.setItem(key, JSON.stringify(value));
  } catch {
    return;
  }
}

export function readStoredUserId(): string {
  return readJson<string>(STORAGE_KEYS.userId, "alice");
}

export function writeStoredUserId(userId: string): void {
  writeJson(STORAGE_KEYS.userId, userId);
}

export function readStoredSessionId(): string {
  return readJson<string>(STORAGE_KEYS.sessionId, "session-demo");
}

export function writeStoredSessionId(sessionId: string): void {
  writeJson(STORAGE_KEYS.sessionId, sessionId);
}

export function readSavedSessions(): string[] {
  return readJson<string[]>(STORAGE_KEYS.savedSessions, ["session-demo"]);
}

export function writeSavedSessions(sessions: string[]): void {
  writeJson(STORAGE_KEYS.savedSessions, sessions);
}

export function readStoredDocuments(): StoredDocument[] {
  return readJson<StoredDocument[]>(STORAGE_KEYS.documents, []);
}

export function writeStoredDocuments(documents: StoredDocument[]): void {
  writeJson(STORAGE_KEYS.documents, documents);
}
