"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { uploadDocument } from "@/lib/api-client";
import type { IngestResult } from "@/lib/types";
import { isAbortError, validateUploadFile } from "@/lib/validation";

interface UseDocumentsResult {
  uploading: boolean;
  error: string | null;
  lastResult: IngestResult | null;
  upload: (file: File) => Promise<IngestResult | null>;
  clearError: () => void;
}

export function useDocuments(
  onIngested?: (result: IngestResult) => void
): UseDocumentsResult {
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [lastResult, setLastResult] = useState<IngestResult | null>(null);
  const controllerRef = useRef<AbortController | null>(null);

  useEffect(() => {
    return () => {
      controllerRef.current?.abort();
      controllerRef.current = null;
    };
  }, []);

  const upload = useCallback(
    async (file: File): Promise<IngestResult | null> => {
      const validationError = validateUploadFile(file);
      if (validationError) {
        setError(validationError);
        return null;
      }

      controllerRef.current?.abort();
      const controller = new AbortController();
      controllerRef.current = controller;

      setUploading(true);
      setError(null);

      try {
        const result = await uploadDocument(file, controller.signal);
        if (controller.signal.aborted) {
          return null;
        }
        setLastResult(result);
        onIngested?.(result);
        return result;
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted) {
          return null;
        }
        setError(err instanceof Error ? err.message : "Failed to ingest document");
        return null;
      } finally {
        if (!controller.signal.aborted) {
          setUploading(false);
        }
      }
    },
    [onIngested]
  );

  const clearError = useCallback(() => {
    setError(null);
  }, []);

  return { uploading, error, lastResult, upload, clearError };
}
