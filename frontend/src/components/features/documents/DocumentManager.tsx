"use client";

import { useWorkspace } from "@/context/WorkspaceContext";
import { useDocuments } from "@/hooks/useDocuments";
import { DocumentList } from "./DocumentList";
import { DocumentUploader } from "./DocumentUploader";

export function DocumentManager() {
  const { documents, addDocument, removeDocument, stageChatFilter } = useWorkspace();
  const { uploading, error, lastResult, upload, clearError } = useDocuments(addDocument);

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-zinc-100">
          Document Ingestion
        </h1>
        <p className="mt-1 text-xs text-zinc-400">
          Upload UTF-8 Markdown and text files to split with hierarchical section breadcrumbs,
          embed into Redis Vector Search, and invalidate stale semantic cache entries.
        </p>
      </div>

      <DocumentUploader
        uploading={uploading}
        error={error}
        lastResult={lastResult}
        onUpload={upload}
        onDismissError={clearError}
      />

      <DocumentList
        documents={documents}
        onQueryDocument={stageChatFilter}
        onRemoveDocument={removeDocument}
      />
    </div>
  );
}
