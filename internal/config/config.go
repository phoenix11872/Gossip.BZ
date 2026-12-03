package config

import (
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	Port             string
	RedisAddr        string
	RedisPassword    string
	GeminiAPIKey     string
	ChunkSize        int
	ChunkOverlap     int
	EmbeddingModel   string
	EmbeddingDim     int
	EmbedBatchSize   int
	EmbedConcurrency int
	LLMTemperature float32
	DefaultTopK int 
	MaxTopK int 
	MaxDistance float32
}

func Load() Config {
	_ = godotenv.Load()
	return Config{
		Port:             GetEnv("PORT", "8080"),
		RedisAddr:        GetEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:    os.Getenv("REDIS_PASSWORD"),
		GeminiAPIKey:     os.Getenv("GEMINI_API_KEY"),
		ChunkSize:        1000,
		ChunkOverlap:     200,
		EmbeddingModel:   "gemini-embedding-001",
		EmbeddingDim:     768, // must match the dim the Redis index is created with
		EmbedBatchSize:   100,
		EmbedConcurrency: 4,
		LLMTemperature: 0.2, 
		DefaultTopK: 5,
		MaxTopK: 10,
		MaxDistance: 0.75,
	}
}

func GetEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}