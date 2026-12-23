export const MAX_IDENTIFIER_LEN = 128;
export const MAX_UPLOAD_BYTES = 20 * 1024 * 1024;

const IDENTIFIER_PATTERN = /^[a-zA-Z0-9_-]+$/;
const TEXT_EXTENSIONS = new Set([".md", ".markdown", ".txt", ".mdx", ".rst", ".csv", ".json", ".yaml", ".yml", ".log"]);

export function validateIdentifier(raw: string, label: string): string | null {
  const value = raw.trim();
  if (!value) {
    return `${label} must not be empty`;
  }
  if (value.length > MAX_IDENTIFIER_LEN) {
    return `${label} exceeds max length of ${MAX_IDENTIFIER_LEN} characters`;
  }
  if (!IDENTIFIER_PATTERN.test(value)) {
    return `${label} may only contain letters, numbers, hyphens, and underscores`;
  }
  return null;
}

export function validateOptionalIdentifier(raw: string, label: string): string | null {
  if (!raw.trim()) {
    return null;
  }
  return validateIdentifier(raw, label);
}

export function validateUploadFile(file: File): string | null {
  if (file.size === 0) {
    return "Document is empty";
  }
  if (file.size > MAX_UPLOAD_BYTES) {
    return "Document exceeds the 20 MB upload limit";
  }
  const dotIndex = file.name.lastIndexOf(".");
  const ext = dotIndex >= 0 ? file.name.slice(dotIndex).toLowerCase() : "";
  const isTextMime = file.type.startsWith("text/") || file.type === "application/json" || file.type === "";
  if (!isTextMime && !TEXT_EXTENSIONS.has(ext)) {
    return "Only UTF-8 text and Markdown documents are supported";
  }
  return null;
}

export function sanitizeTags(tags: string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of tags) {
    const cleaned = raw.replace(/,/g, " ").trim();
    if (!cleaned) {
      continue;
    }
    const key = cleaned.toLowerCase();
    if (seen.has(key)) {
      continue;
    }
    seen.add(key);
    out.push(cleaned);
  }
  return out;
}

export function isAbortError(error: unknown): boolean {
  return error instanceof DOMException && error.name === "AbortError";
}
