package config

import (
	"fmt"
	"os"
)

type Config struct {
	Port          string
	DatabaseURL   string
	VLLMURL       string
	VLLMSecret    string
	TranscribeURL string
	JWTSecret     string
	JWTIssuer     string
	JWTAudience   string
	JWTAlg        string
}

func Load() *Config {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbHost := getEnv("DB_HOST", "")
		dbPort := getEnv("DB_PORT", "")
		dbName := getEnv("DB_NAME", "")
		dbUser := getEnv("DB_USER", "")
		dbPass := getEnv("DB_PASSWORD", "")
		dbURL = fmt.Sprintf("postgresql://%s:%s@%s:%s/%s", dbUser, dbPass, dbHost, dbPort, dbName)
	}

	return &Config{
		Port:          getEnv("PORT", "8010"),
		DatabaseURL:   dbURL,
		VLLMURL:       getEnv("MODEL_SERVER_URL", getEnv("VLLM_URL", "")),
		VLLMSecret:    getEnv("VLLM_SECRET_KEY", getEnv("VLLM_SECRET_KEY", "")),
		TranscribeURL: getEnv("TRANSRIBE_SERVICE_URL", ""),
		JWTSecret:     getEnv("JWT_SECRET", getEnv("SECRET_KEY", "")),
		JWTIssuer:     getEnv("SECRET_ISS", getEnv("JWT_ISSUER", "")),
		JWTAudience:   getEnv("SECRET_AUD", ""),
		JWTAlg:        getEnv("JWT_ALG", "HS256"),
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
