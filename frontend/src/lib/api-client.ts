import type {
  AskRequest,
  AskResult,
  AuthCredentialsRequest,
  AuthResponse,
  ClearSessionResponse,
  CreateMemoryRequest,
  DeleteMemoryResponse,
  HealthReport,
  IngestResult,
  LogoutResponse,
  MemoryRecord,
  MetricsSnapshot,
  SessionHistoryResponse,
  UserMemoriesResponse,
} from "./types";

const DEFAULT_API_BASE_URL = "http://localhost:8080";

const unauthorizedListeners = new Set<() => void>();

export function onUnauthorized(listener: () => void): () => void {
  unauthorizedListeners.add(listener);
  return () => {
    unauthorizedListeners.delete(listener);
  };
}

function notifyUnauthorized(): void {
  for (const listener of unauthorizedListeners) {
    listener();
  }
}

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

export function getApiBaseUrl(): string {
  const configured = process.env.NEXT_PUBLIC_API_BASE_URL?.trim();
  const base = configured && configured.length > 0 ? configured : DEFAULT_API_BASE_URL;
  return base.replace(/\/+$/, "");
}

async function parseErrorMessage(response: Response): Promise<string> {
  try {
    const body = (await response.json()) as { error?: string };
    if (body && typeof body.error === "string" && body.error.trim().length > 0) {
      return body.error;
    }
  } catch {
    return `${response.status} ${response.statusText}`;
  }
  return `${response.status} ${response.statusText}`;
}

async function requestJson<T>(
  path: string,
  init: RequestInit = {},
  options: { allowedStatuses?: number[]; notifyOn401?: boolean } = {}
): Promise<T> {
  const { allowedStatuses = [], notifyOn401 = true } = options;
  const url = `${getApiBaseUrl()}${path}`;
  let response: Response;
  try {
    response = await fetch(url, {
      credentials: "include",
      ...init,
    });
  } catch (error) {
    if (error instanceof DOMException && error.name === "AbortError") {
      throw error;
    }
    throw new ApiError(0, `Unable to reach backend at ${getApiBaseUrl()}`);
  }

  if (!response.ok && !allowedStatuses.includes(response.status)) {
    if (response.status === 401 && notifyOn401) {
      notifyUnauthorized();
    }
    const message = await parseErrorMessage(response);
    throw new ApiError(response.status, message);
  }

  return (await response.json()) as T;
}

export function registerUser(
  payload: AuthCredentialsRequest,
  signal?: AbortSignal
): Promise<AuthResponse> {
  return requestJson<AuthResponse>(
    "/api/v1/auth/register",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
      signal,
    },
    { notifyOn401: false }
  );
}

export function loginUser(
  payload: AuthCredentialsRequest,
  signal?: AbortSignal
): Promise<AuthResponse> {
  return requestJson<AuthResponse>(
    "/api/v1/auth/login",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
      signal,
    },
    { notifyOn401: false }
  );
}

export function logoutUser(signal?: AbortSignal): Promise<LogoutResponse> {
  return requestJson<LogoutResponse>(
    "/api/v1/auth/logout",
    {
      method: "POST",
      signal,
    },
    { notifyOn401: false }
  );
}

export function getCurrentUser(signal?: AbortSignal): Promise<AuthResponse> {
  return requestJson<AuthResponse>(
    "/api/v1/auth/me",
    {
      method: "GET",
      signal,
    },
    { notifyOn401: false }
  );
}

export function getHealth(signal?: AbortSignal): Promise<HealthReport> {
  return requestJson<HealthReport>(
    "/health",
    { method: "GET", signal },
    { allowedStatuses: [503], notifyOn401: false }
  );
}

export function getMetrics(signal?: AbortSignal): Promise<MetricsSnapshot> {
  return requestJson<MetricsSnapshot>("/metrics", { method: "GET", signal });
}

export function uploadDocument(file: File, signal?: AbortSignal): Promise<IngestResult> {
  const formData = new FormData();
  formData.append("file", file);
  return requestJson<IngestResult>("/api/v1/documents", {
    method: "POST",
    body: formData,
    signal,
  });
}

export function askQuestion(payload: AskRequest, signal?: AbortSignal): Promise<AskResult> {
  return requestJson<AskResult>("/api/v1/ask", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
    signal,
  });
}

export function getSession(sessionId: string, signal?: AbortSignal): Promise<SessionHistoryResponse> {
  const encoded = encodeURIComponent(sessionId);
  return requestJson<SessionHistoryResponse>(`/api/v1/sessions/${encoded}`, {
    method: "GET",
    signal,
  });
}

export function deleteSession(sessionId: string, signal?: AbortSignal): Promise<ClearSessionResponse> {
  const encoded = encodeURIComponent(sessionId);
  return requestJson<ClearSessionResponse>(`/api/v1/sessions/${encoded}`, {
    method: "DELETE",
    signal,
  });
}

export function getUserMemories(
  userId: string,
  options: { query?: string; limit?: number; signal?: AbortSignal } = {}
): Promise<UserMemoriesResponse> {
  const encoded = encodeURIComponent(userId);
  const params = new URLSearchParams();
  if (options.query && options.query.trim().length > 0) {
    params.set("q", options.query.trim());
  }
  if (options.limit && options.limit > 0) {
    params.set("limit", String(options.limit));
  }
  const qs = params.toString();
  const suffix = qs ? `?${qs}` : "";
  return requestJson<UserMemoriesResponse>(`/api/v1/users/${encoded}/memories${suffix}`, {
    method: "GET",
    signal: options.signal,
  });
}

export function createUserMemory(
  userId: string,
  payload: CreateMemoryRequest,
  signal?: AbortSignal
): Promise<MemoryRecord> {
  const encoded = encodeURIComponent(userId);
  return requestJson<MemoryRecord>(`/api/v1/users/${encoded}/memories`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
    signal,
  });
}

export function deleteMemory(memoryId: string, signal?: AbortSignal): Promise<DeleteMemoryResponse> {
  const encoded = encodeURIComponent(memoryId);
  return requestJson<DeleteMemoryResponse>(`/api/v1/memories/${encoded}`, {
    method: "DELETE",
    signal,
  });
}
