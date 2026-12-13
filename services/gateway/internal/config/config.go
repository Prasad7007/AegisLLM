package config

import (
	"os"
	"strconv"
)

/*
Config holds runtime configuration values for the AegisLLM gateway service.
Fields are populated from environment variables with sensible local defaults.
*/
type Config struct {
	GatewayPort              string
	EmbedderGRPCAddr         string
	RedisAddr                string
	RedisPassword            string
	GroqAPIKey               string
	GroqBaseURL              string
	CacheSimilarityThreshold float64
	CacheMaxTemperature      float64
	CacheTTLSeconds          int
	LogLevel                 string
}

/*
Load reads environment variables and returns a populated Config struct.

Inputs:
  - None (reads process environment variables).

Outputs:
  - Config: Populated gateway configuration with defaults applied.
*/
func Load() Config {
	return Config{
		GatewayPort:              getEnv("GATEWAY_PORT", "8080"),
		EmbedderGRPCAddr:         getEnv("EMBEDDER_GRPC_ADDR", "localhost:50051"),
		RedisAddr:                getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:            getEnv("REDIS_PASSWORD", ""),
		GroqAPIKey:               getEnv("GROQ_API_KEY", ""),
		GroqBaseURL:              getEnv("GROQ_BASE_URL", "https://api.groq.com/openai/v1"),
		CacheSimilarityThreshold: getEnvFloat("CACHE_SIMILARITY_THRESHOLD", 0.95),
		CacheMaxTemperature:      getEnvFloat("CACHE_MAX_TEMPERATURE", 0.2),
		CacheTTLSeconds:          getEnvInt("CACHE_TTL_SECONDS", 86400),
		LogLevel:                 getEnv("LOG_LEVEL", "info"),
	}
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		if parsed, err := strconv.ParseFloat(val, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		if parsed, err := strconv.Atoi(val); err == nil {
			return parsed
		}
	}
	return fallback
}
