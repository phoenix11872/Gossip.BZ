export interface AskFilter {
  documentUid?: string;
  fileName?: string;
  section?: string;
}

export interface AppliedFilters {
  documentUid?: string;
  fileName?: string;
  fileNameTerms?: string[];
  sectionTerms?: string[];
  source?: string;
  memoryBoostTopics?: string[];
  fallbackUnfiltered?: boolean;
}

export interface SourceHit {
  documentUid: string;
  fileName: string;
  sectionHeading?: string;
  text: string;
  index: number;
  distance: number;
}

export type MemoryType = "semantic" | "episodic";

export interface MemoryRecord {
  id: string;
  text: string;
  userId?: string;
  sessionId?: string;
  namespace?: string;
  memoryType?: string;
  topics?: string[];
  entities?: string[];
  distance?: number;
  createdAt?: string;
}

export interface AskRequest {
  userId?: string;
  sessionId?: string;
  question: string;
}

export interface AskResult {
  userId?: string;
  sessionId?: string;
  answer: string;
  rewrittenQuestion?: string;
  sources: SourceHit[];
  appliedFilters?: AppliedFilters;
  memoriesUsed?: MemoryRecord[];
  conversationSummarized?: boolean;
  cached: boolean;
  cacheDistance?: number;
  matchedQuestion?: string;
  degraded?: string[];
  latencyMs: number;
}

export interface IngestResult {
  documentUid: string;
  fileName: string;
  chunkCount: number;
  chunker: string;
}

export interface StoredDocument extends IngestResult {
  uploadedAt: string;
}

export interface SessionMessage {
  role: "user" | "assistant" | string;
  content: string;
  timestamp: string;
}

export interface SessionHistoryResponse {
  sessionId: string;
  summary?: string;
  messages: SessionMessage[];
  count: number;
  ttlSeconds: number;
  remainingTtlSeconds: number;
  expiresAt?: string;
}

export interface ClearSessionResponse {
  sessionId: string;
  cleared: boolean;
}

export interface UserMemoriesResponse {
  userId: string;
  query?: string;
  memories: MemoryRecord[];
  count: number;
}

export interface CreateMemoryRequest {
  text: string;
  memoryType?: MemoryType;
  topics?: string[];
  entities?: string[];
}

export interface DeleteMemoryResponse {
  memoryId: string;
  deleted: boolean;
}

export interface MetricsSnapshot {
  hits: number;
  misses: number;
  totalRequests: number;
  hitRate: number;
  avgCachedLatencyMs: number;
  avgUncachedLatencyMs: number;
  latencySpeedupFactor: number;
  estimatedCostSavingsUsd: number;
  totalLlmCostUsd: number;
  savedPromptTokens: number;
  savedCompletionTokens: number;
  similarityThreshold: number;
}

export type BreakerState = "closed" | "open" | "half_open";

export interface BreakerSnapshot {
  name: string;
  state: BreakerState;
  consecutiveFailures: number;
  lastFailure?: string;
  lastError?: string;
}

export type ComponentStatus = "ok" | "degraded" | "unhealthy" | "disabled";

export interface ComponentHealth {
  status: ComponentStatus;
  essential: boolean;
  message?: string;
  breaker?: BreakerSnapshot;
}

export type OverallHealthStatus = "ok" | "degraded" | "unhealthy";

export interface HealthReport {
  status: OverallHealthStatus;
  components: Record<string, ComponentHealth>;
}

export interface ChatTurn {
  id: string;
  role: "user" | "assistant";
  content: string;
  timestamp: string;
  meta?: AskResult;
  pending?: boolean;
  error?: string;
}

export interface AuthUser {
  id: string;
  username: string;
  createdAt: string;
}

export interface AuthCredentialsRequest {
  username: string;
  password: string;
}

export interface AuthResponse {
  user: AuthUser;
}

export interface LogoutResponse {
  loggedOut: boolean;
}
