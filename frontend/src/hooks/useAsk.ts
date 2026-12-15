"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { askQuestion } from "@/lib/api-client";
import type { AskFilter, AskRequest, AskResult, ChatTurn, SessionMessage } from "@/lib/types";
import { isAbortError, validateOptionalIdentifier } from "@/lib/validation";

interface UseAskOptions {
  userId: string;
  sessionId: string;
  onSessionResolved?: (resolvedSessionId: string) => void;
  onTurnComplete?: (result: AskResult) => void;
}

interface SendOptions {
  topK?: number;
  filters?: AskFilter;
}

interface UseAskResult {
  turns: ChatTurn[];
  isAsking: boolean;
  error: string | null;
  send: (question: string, options?: SendOptions) => Promise<void>;
  cancel: () => void;
  resetTurns: () => void;
  hydrateFromSession: (messages: SessionMessage[]) => void;
}

function buildFilterPayload(filters?: AskFilter): AskFilter | undefined {
  if (!filters) {
    return undefined;
  }
  const documentUid = filters.documentUid?.trim() || undefined;
  const fileName = filters.fileName?.trim() || undefined;
  const section = filters.section?.trim() || undefined;
  if (!documentUid && !fileName && !section) {
    return undefined;
  }
  return { documentUid, fileName, section };
}

export function useAsk({
  userId,
  sessionId,
  onSessionResolved,
  onTurnComplete,
}: UseAskOptions): UseAskResult {
  const [turns, setTurns] = useState<ChatTurn[]>([]);
  const [isAsking, setIsAsking] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const controllerRef = useRef<AbortController | null>(null);
  const metaByAnswerRef = useRef<Map<string, AskResult>>(new Map());

  useEffect(() => {
    return () => {
      controllerRef.current?.abort();
      controllerRef.current = null;
    };
  }, []);

  const hydrateFromSession = useCallback((messages: SessionMessage[]) => {
    setTurns(
      messages.map((msg, idx) => {
        const role = msg.role === "user" ? "user" : "assistant";
        const cachedMeta = role === "assistant" ? metaByAnswerRef.current.get(msg.content) : undefined;
        return {
          id: `session-${idx}-${msg.timestamp}`,
          role,
          content: msg.content,
          timestamp: msg.timestamp,
          meta: cachedMeta,
        };
      })
    );
  }, []);

  const resetTurns = useCallback(() => {
    controllerRef.current?.abort();
    controllerRef.current = null;
    setTurns([]);
    setError(null);
    setIsAsking(false);
  }, []);

  const cancel = useCallback(() => {
    controllerRef.current?.abort();
    controllerRef.current = null;
    setIsAsking(false);
    setTurns((prev) => prev.filter((item) => !item.pending));
  }, []);

  const send = useCallback(
    async (rawQuestion: string, options: SendOptions = {}) => {
      const question = rawQuestion.trim();
      if (!question) {
        setError("Question is required");
        return;
      }

      const userErr = validateOptionalIdentifier(userId, "User ID");
      if (userErr) {
        setError(userErr);
        return;
      }

      const sessionErr = validateOptionalIdentifier(sessionId, "Session ID");
      if (sessionErr) {
        setError(sessionErr);
        return;
      }

      controllerRef.current?.abort();
      const controller = new AbortController();
      controllerRef.current = controller;

      const now = new Date().toISOString();
      const userTurnId = `user-${Date.now()}`;
      const pendingTurnId = `assistant-${Date.now()}`;

      setError(null);
      setIsAsking(true);
      setTurns((prev) => [
        ...prev,
        {
          id: userTurnId,
          role: "user",
          content: question,
          timestamp: now,
        },
        {
          id: pendingTurnId,
          role: "assistant",
          content: "",
          timestamp: now,
          pending: true,
        },
      ]);

      const payload: AskRequest = {
        question,
      };
      if (userId.trim()) {
        payload.userId = userId.trim();
      }
      if (sessionId.trim()) {
        payload.sessionId = sessionId.trim();
      }
      if (options.topK && options.topK > 0) {
        payload.topK = options.topK;
      }
      const cleanFilters = buildFilterPayload(options.filters);
      if (cleanFilters) {
        payload.filters = cleanFilters;
      }

      try {
        const result = await askQuestion(payload, controller.signal);
        if (controller.signal.aborted) {
          return;
        }
        metaByAnswerRef.current.set(result.answer, result);
        if (metaByAnswerRef.current.size > 100) {
          const oldestKey = metaByAnswerRef.current.keys().next().value;
          if (oldestKey) {
            metaByAnswerRef.current.delete(oldestKey);
          }
        }

        setTurns((prev) =>
          prev.map((item) =>
            item.id === pendingTurnId
              ? {
                  ...item,
                  content: result.answer,
                  timestamp: new Date().toISOString(),
                  pending: false,
                  meta: result,
                }
              : item
          )
        );

        if (result.sessionId && result.sessionId !== sessionId.trim()) {
          onSessionResolved?.(result.sessionId);
        }
        onTurnComplete?.(result);
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted) {
          return;
        }
        const message = err instanceof Error ? err.message : "Failed to answer question";
        setError(message);
        setTurns((prev) =>
          prev.map((item) =>
            item.id === pendingTurnId
              ? {
                  ...item,
                  pending: false,
                  error: message,
                }
              : item
          )
        );
      } finally {
        if (!controller.signal.aborted) {
          setIsAsking(false);
        }
      }
    },
    [onSessionResolved, onTurnComplete, sessionId, userId]
  );

  return { turns, isAsking, error, send, cancel, resetTurns, hydrateFromSession };
}
