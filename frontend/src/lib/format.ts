export function formatLatency(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) {
    return "0 ms";
  }
  if (ms < 1000) {
    return `${ms.toFixed(ms < 10 ? 2 : 0)} ms`;
  }
  return `${(ms / 1000).toFixed(2)} s`;
}

export function formatUsd(amount: number): string {
  if (!Number.isFinite(amount)) {
    return "$0.0000";
  }
  if (amount > 0 && amount < 0.01) {
    return `$${amount.toFixed(5)}`;
  }
  return `$${amount.toFixed(4)}`;
}

export function formatPercent(ratio: number): string {
  if (!Number.isFinite(ratio)) {
    return "0.0%";
  }
  return `${(ratio * 100).toFixed(1)}%`;
}

export function formatSimilarity(distance: number): string {
  if (!Number.isFinite(distance)) {
    return "0%";
  }
  const similarity = Math.max(0, Math.min(1, 1 - distance));
  return `${(similarity * 100).toFixed(1)}%`;
}

export function formatNumber(value: number): string {
  if (!Number.isFinite(value)) {
    return "0";
  }
  return new Intl.NumberFormat("en-US").format(value);
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return "0 B";
  }
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function formatTimestamp(iso?: string): string {
  if (!iso) {
    return "";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  return new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

export function generateSessionId(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return `session-${crypto.randomUUID().slice(0, 8)}`;
  }
  return `session-${Date.now().toString(36)}`;
}
