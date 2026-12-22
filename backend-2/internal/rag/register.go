package rag

import (
	"fmt"
	"log"
	"strings"

	"ticketBooking/internal/auth"
	"ticketBooking/internal/config"
	middleware "ticketBooking/internal/middlewares"

	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

// RAGRegisterRoutes wires the isolated RAG feature into the existing API group.
// It never returns an error and never panics: any configuration/migration
// problem simply leaves RAG disabled while existing routes keep working.
func RAGRegisterRoutes(api *echo.Group, db *gorm.DB, cfg config.Config) {
	jwtSvc := auth.NewJWTService(cfg.JwtSecret)

	h := NewDisabledHandler("RAG is disabled. Set RAG_ENABLED=true and configure the RAG provider to enable it.")
	switch {
	case !cfg.Rag.Enabled:
		log.Printf("[RAG] disabled (RAG_ENABLED=false)")
	default:
		rcfg := cfg.Rag
		effectiveStore, err := Migrate(db, rcfg)
		if err != nil {
			log.Printf("[RAG] disabled: database migration failed: %v", err)
			h = NewDisabledHandler("RAG is unavailable because its database setup failed. Check backend logs.")
			break
		}
		// Use the store Migrate actually enabled (may fall back from pgvector → jsonb).
		rcfg.VectorStore = effectiveStore
		svc, err := buildService(db, rcfg)
		if err != nil {
			log.Printf("[RAG] disabled: invalid configuration: %v", err)
			h = NewDisabledHandler("RAG is not configured correctly. Check backend logs.")
			break
		}
		h = NewHandler(svc)
		log.Printf("[RAG] enabled (vector_store=%s, chat_model=%s, embedding_model=%s, dimensions=%d)",
			rcfg.VectorStore, rcfg.LLMModel, rcfg.EmbeddingModel, rcfg.EmbeddingDimensions)
	}

	g := api.Group("/rag")
	g.GET("/status", h.Status)
	g.POST("/chat", h.Chat)

	admin := g.Group("/admin", middleware.AuthMiddleware(jwtSvc), middleware.AdminMiddleware())
	admin.GET("/documents", h.ListDocuments)
	admin.POST("/documents", h.CreateDocument)
	admin.DELETE("/documents/:id", h.DeleteDocument)
	admin.POST("/documents/:id/reindex", h.ReindexDocument)
	admin.POST("/sync", h.Sync)
	admin.POST("/search", h.TestRetrieval)
}

func buildService(db *gorm.DB, rcfg config.RagConfig) (*Service, error) {
	store := strings.ToLower(strings.TrimSpace(rcfg.VectorStore))
	if store != VectorStorePgvector && store != VectorStoreJSONB {
		return nil, fmt.Errorf("unsupported RAG_VECTOR_STORE %q (use pgvector or jsonb)", rcfg.VectorStore)
	}
	if rcfg.EmbeddingDimensions <= 0 {
		return nil, fmt.Errorf("RAG_EMBEDDING_DIMENSIONS must be greater than zero")
	}
	if rcfg.ChunkSize < 200 {
		return nil, fmt.Errorf("RAG_CHUNK_SIZE must be at least 200")
	}
	if rcfg.ChunkOverlap < 0 || rcfg.ChunkOverlap >= rcfg.ChunkSize {
		return nil, fmt.Errorf("RAG_CHUNK_OVERLAP must be between 0 and RAG_CHUNK_SIZE")
	}
	if rcfg.MinScore < 0 || rcfg.MinScore > 1 {
		return nil, fmt.Errorf("RAG_MIN_SCORE must be between 0 and 1")
	}
	if rcfg.RateLimitPerMin < 0 {
		return nil, fmt.Errorf("RAG_RATE_LIMIT_PER_MIN cannot be negative")
	}
	chatModel, err := NewChatModel(rcfg)
	if err != nil {
		return nil, err
	}
	embedder, err := NewEmbedder(rcfg)
	if err != nil {
		return nil, err
	}
	repo := NewRepository(db, rcfg)
	return NewService(rcfg, repo, embedder, chatModel), nil
}
