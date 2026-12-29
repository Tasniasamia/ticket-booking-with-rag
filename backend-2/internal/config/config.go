
package config

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// RagConfig holds all configuration for the isolated RAG module.
// Missing or invalid values never prevent the existing application from starting.
type RagConfig struct {
	Enabled             bool
	VectorStore         string
	LLMProvider         string
	LLMBaseURL          string
	LLMAPIKey           string
	LLMModel            string
	LLMMaxTokens        int
	LLMTimeout          time.Duration
	EmbeddingProvider   string
	EmbeddingBaseURL    string
	EmbeddingAPIKey     string
	EmbeddingModel      string
	EmbeddingDimensions int
	TopK                int
	MinScore            float64
	ChunkSize           int
	ChunkOverlap        int
	RateLimitPerMin     int
	AppURL              string
	AppName             string
}

type Config struct {
	Dsn                 string
	Port                string
	JwtSecret           string
	CloudinaryCloudName string
	CloudinaryAPIKey    string
	CloudinaryAPISecret string
	AppEnv              string

	SMTPHost     string
	SMTPPort     string
	SMTPEmail    string
	SMTPPassword string

	BrevoAPIKey    string
	BrevoFromEmail string
	BrevoFromName  string

	RedisURL  string
	RedisAddr string

	Rag RagConfig
}

func loadRagConfig() RagConfig {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("RAG_LLM_PROVIDER")))
	if provider == "" {
		provider = "openrouter"
	}

	llmBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("RAG_LLM_BASE_URL")), "/")
	if llmBaseURL == "" && provider == "openrouter" {
		llmBaseURL = "https://openrouter.ai/api/v1"
	}

	embeddingProvider := strings.ToLower(strings.TrimSpace(os.Getenv("RAG_EMBEDDING_PROVIDER")))
	if embeddingProvider == "" {
		embeddingProvider = provider
	}

	embeddingBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("RAG_EMBEDDING_BASE_URL")), "/")
	if embeddingBaseURL == "" {
		embeddingBaseURL = llmBaseURL
	}

	embeddingAPIKey := strings.TrimSpace(os.Getenv("RAG_EMBEDDING_API_KEY"))
	if embeddingAPIKey == "" {
		embeddingAPIKey = strings.TrimSpace(os.Getenv("RAG_LLM_API_KEY"))
	}

	embeddingModel := strings.TrimSpace(os.Getenv("RAG_EMBEDDING_MODEL"))
	if embeddingModel == "" {
		embeddingModel = "openai/text-embedding-3-small"
	}

	vectorStore := strings.ToLower(strings.TrimSpace(os.Getenv("RAG_VECTOR_STORE")))
	if vectorStore == "" {
		// jsonb works on any Postgres without extensions.
		// Set RAG_VECTOR_STORE=pgvector when the database has the vector extension enabled.
		vectorStore = "jsonb"
	}

	appName := strings.TrimSpace(os.Getenv("RAG_APP_NAME"))
	if appName == "" {
		appName = "TicketBooking"
	}

	return RagConfig{
		Enabled:             envBool("RAG_ENABLED", false),
		VectorStore:         vectorStore,
		LLMProvider:          provider,
		LLMBaseURL:           llmBaseURL,
		LLMAPIKey:            strings.TrimSpace(os.Getenv("RAG_LLM_API_KEY")),
		LLMModel:             strings.TrimSpace(os.Getenv("RAG_LLM_MODEL")),
		LLMMaxTokens:         envInt("RAG_LLM_MAX_TOKENS", 1200),
		LLMTimeout:           time.Duration(envInt("RAG_LLM_TIMEOUT_SECONDS", 60)) * time.Second,
		EmbeddingProvider:    embeddingProvider,
		EmbeddingBaseURL:     embeddingBaseURL,
		EmbeddingAPIKey:      embeddingAPIKey,
		EmbeddingModel:       embeddingModel,
		EmbeddingDimensions:  envInt("RAG_EMBEDDING_DIMENSIONS", 1536),
		TopK:                 envInt("RAG_TOP_K", 6),
		MinScore:             envFloat("RAG_MIN_SCORE", 0.30),
		ChunkSize:            envInt("RAG_CHUNK_SIZE", 1000),
		ChunkOverlap:         envInt("RAG_CHUNK_OVERLAP", 150),
		RateLimitPerMin:      envInt("RAG_RATE_LIMIT_PER_MIN", 20),
		AppURL:               strings.TrimRight(strings.TrimSpace(os.Getenv("RAG_APP_URL")), "/"),
		AppName:              appName,
	}
}

func envBool(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}

	v, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}

	return v
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}

	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}

	return v
}

func envFloat(key string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}

	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return fallback
	}

	return v
}

func LoadConfig() Config {
	err := godotenv.Load()
	if err != nil {
		log.Println("Warning: .env file not found, using environment variables")
	}

	return Config{
		Dsn:                 os.Getenv("DATABASE_URL"),
		Port:                os.Getenv("PORT"),
		JwtSecret:           os.Getenv("JWTSECRET"),
		CloudinaryCloudName: os.Getenv("CLOUDINARY_CLOUD_NAME"),
		CloudinaryAPIKey:    os.Getenv("CLOUDINARY_API_KEY"),
		CloudinaryAPISecret: os.Getenv("CLOUDINARY_API_SECRET"),
		AppEnv:              os.Getenv("APP_ENV"),

		SMTPHost:     os.Getenv("SMTP_HOST"),
		SMTPPort:     os.Getenv("SMTP_PORT"),
		SMTPEmail:    os.Getenv("SMTP_EMAIL"),
		SMTPPassword: os.Getenv("SMTP_PASSWORD"),

		BrevoAPIKey:    strings.TrimSpace(os.Getenv("BREVO_API_KEY")),
		BrevoFromEmail: strings.TrimSpace(os.Getenv("BREVO_FROM_EMAIL")),
		BrevoFromName:  strings.TrimSpace(os.Getenv("BREVO_FROM_NAME")),

		RedisURL:  os.Getenv("REDIS_URL"),
		RedisAddr: os.Getenv("REDIS_ADDR"),

		Rag: loadRagConfig(),
	}
}
