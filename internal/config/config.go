package config

import (
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Port                          string
	ClientURL                     string
	RedisAddr                     string
	RedisPassword                 string
	PostgresDSN                   string
	AuthSessionTTL                time.Duration
	AuthCookieName                string
	AuthCookieSecure              bool
	GeminiAPIKey                  string
	ChunkSize                     int
	ChunkOverlap                  int
	EmbeddingModel                string
	EmbeddingDim                  int
	EmbedBatchSize                int
	EmbedConcurrency              int
	LLMModel                      string
	LLMTemperature                float32
	DefaultTopK                   int
	MaxTopK                       int
	MaxDistance                   float32
	CacheSimilarityThreshold      float32
	CacheTTL                      time.Duration
	SessionTTL                    time.Duration
	SessionMaxMessages            int
	SessionHistoryLimit           int
	SessionSummaryTokenThreshold  int
	SessionRecentMessages         int
	SessionSummaryTimeout         time.Duration
	LLMInputCostPer1M             float64
	LLMOutputCostPer1M            float64
	FallbackLLMCostUSD            float64
	MemoryEnabled                 bool
	MemoryServerURL               string
	MemoryNamespace               string
	MemorySearchLimit             int
	MemoryDistanceThreshold       float32
	MemoryHTTPTimeout             time.Duration
	MemoryExtractTimeout          time.Duration
	MemoryRecallTimeout           time.Duration
	MemorySectionBoost            float32
	FilterExtractTimeout          time.Duration
	NonCriticalTimeout            time.Duration
	RewriteTimeout                time.Duration
	BreakerFailureThreshold       int
	BreakerCooldown               time.Duration
}

func Load() Config {
	_ = godotenv.Load()
	return Config{
		Port:                         GetEnv("PORT", "8080"),
		ClientURL:                    GetEnv("clientUrl", "http://localhost:3000"),
		RedisAddr:                    GetEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:                os.Getenv("REDIS_PASSWORD"),
		PostgresDSN:                  GetEnv("DATABASE_URL", "postgres://gossipz:gossipz@localhost:5432/gossipz?sslmode=disable"),
		AuthSessionTTL:               GetEnvDuration("AUTH_SESSION_TTL", 24*time.Hour),
		AuthCookieName:               GetEnv("AUTH_COOKIE_NAME", "gossipz_session"),
		AuthCookieSecure:             GetEnvBool("AUTH_COOKIE_SECURE", false),
		GeminiAPIKey:                 os.Getenv("GEMINI_API_KEY"),
		ChunkSize:                    GetEnvInt("CHUNK_SIZE", 1000),
		ChunkOverlap:                 GetEnvNonNegativeInt("CHUNK_OVERLAP", 200),
		EmbeddingModel:               GetEnv("EMBEDDING_MODEL", "gemini-embedding-001"),
		EmbeddingDim:                 GetEnvInt("EMBEDDING_DIM", 768),
		EmbedBatchSize:               GetEnvInt("EMBED_BATCH_SIZE", 100),
		EmbedConcurrency:             GetEnvInt("EMBED_CONCURRENCY", 4),
		LLMModel:                     GetEnv("LLM_MODEL", "gemini-3.5-flash-lite"),
		LLMTemperature:               GetEnvFloat32("LLM_TEMPERATURE", 0.2),
		DefaultTopK:                  GetEnvInt("DEFAULT_TOP_K", 5),
		MaxTopK:                      GetEnvInt("MAX_TOP_K", 10),
		MaxDistance:                  GetEnvFloat32("MAX_DISTANCE", 0.75),
		CacheSimilarityThreshold:     GetEnvFloat32("CACHE_SIMILARITY_THRESHOLD", 0.15),
		CacheTTL:                     GetEnvDuration("CACHE_TTL", 24*time.Hour),
		SessionTTL:                   GetEnvDuration("SESSION_TTL", 24*time.Hour),
		SessionMaxMessages:           GetEnvInt("SESSION_MAX_MESSAGES", 20),
		SessionHistoryLimit:          GetEnvInt("SESSION_HISTORY_LIMIT", 10),
		SessionSummaryTokenThreshold: GetEnvInt("SESSION_SUMMARY_TOKEN_THRESHOLD", 1500),
		SessionRecentMessages:        GetEnvInt("SESSION_RECENT_MESSAGES", 6),
		SessionSummaryTimeout:        GetEnvDuration("SESSION_SUMMARY_TIMEOUT", 8*time.Second),
		LLMInputCostPer1M:            GetEnvFloat64("LLM_INPUT_COST_PER_1M", 0.15),
		LLMOutputCostPer1M:           GetEnvFloat64("LLM_OUTPUT_COST_PER_1M", 0.60),
		FallbackLLMCostUSD:           GetEnvFloat64("FALLBACK_LLM_COST_USD", 0.0005),
		MemoryEnabled:                GetEnvBool("MEMORY_ENABLED", true),
		MemoryServerURL:              GetEnv("MEMORY_SERVER_URL", "http://localhost:8000"),
		MemoryNamespace:              GetEnv("MEMORY_NAMESPACE", "gossipz"),
		MemorySearchLimit:            GetEnvInt("MEMORY_SEARCH_LIMIT", 5),
		MemoryDistanceThreshold:      GetEnvFloat32("MEMORY_DISTANCE_THRESHOLD", 0.45),
		MemoryHTTPTimeout:            GetEnvDuration("MEMORY_HTTP_TIMEOUT", 5*time.Second),
		MemoryExtractTimeout:         GetEnvDuration("MEMORY_EXTRACT_TIMEOUT", 15*time.Second),
		MemoryRecallTimeout:          GetEnvDuration("MEMORY_RECALL_TIMEOUT", 2*time.Second),
		MemorySectionBoost:           GetEnvFloat32("MEMORY_SECTION_BOOST", 0.08),
		FilterExtractTimeout:         GetEnvDuration("FILTER_EXTRACT_TIMEOUT", 3*time.Second),
		NonCriticalTimeout:           GetEnvDuration("NON_CRITICAL_TIMEOUT", 2*time.Second),
		RewriteTimeout:               GetEnvDuration("REWRITE_TIMEOUT", 5*time.Second),
		BreakerFailureThreshold:      GetEnvInt("BREAKER_FAILURE_THRESHOLD", 3),
		BreakerCooldown:              GetEnvDuration("BREAKER_COOLDOWN", 30*time.Second),
	}
}

func GetEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func GetEnvFloat32(key string, fallback float32) float32 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(v, 32)
	if err != nil {
		return fallback
	}
	return float32(parsed)
}

func GetEnvFloat64(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return parsed
}

func GetEnvDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(v)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func GetEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func GetEnvNonNegativeInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func GetEnvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}
