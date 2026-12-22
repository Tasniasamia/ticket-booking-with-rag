package dto

import "time"

type Citation struct {
	Index      int     `json:"index"`
	DocumentID uint    `json:"document_id"`
	Title      string  `json:"title"`
	SourceType string  `json:"source_type"`
	SourceURL  string  `json:"source_url"`
	Language   string  `json:"language"`
	Excerpt    string  `json:"excerpt"`
	Score      float64 `json:"score"`
}

type ChatResponse struct {
	Answer    string     `json:"answer"`
	Citations []Citation `json:"citations"`
	Grounded  bool       `json:"grounded"`
	Model     string     `json:"model,omitempty"`
}

type StatusResponse struct {
	Enabled             bool       `json:"enabled"`
	Configured          bool       `json:"configured"`
	VectorStore         string     `json:"vector_store,omitempty"`
	ChatModel           string     `json:"chat_model,omitempty"`
	EmbeddingModel      string     `json:"embedding_model,omitempty"`
	EmbeddingDimensions int        `json:"embedding_dimensions,omitempty"`
	DocumentCount       int64      `json:"document_count"`
	IndexedDocuments    int64      `json:"indexed_documents"`
	ChunkCount          int64      `json:"chunk_count"`
	LastIndexedAt       *time.Time `json:"last_indexed_at,omitempty"`
	Message             string     `json:"message,omitempty"`
}

type DocumentResponse struct {
	ID           uint      `json:"id"`
	Title        string    `json:"title"`
	SourceType   string    `json:"source_type"`
	SourceID     *uint     `json:"source_id,omitempty"`
	SourceURL    string    `json:"source_url"`
	Language     string    `json:"language"`
	Status       string    `json:"status"`
	ErrorMessage string    `json:"error_message,omitempty"`
	ChunkCount   int       `json:"chunk_count"`
	ContentHash  string    `json:"content_hash"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type SyncResponse struct {
	DocumentsSeen int      `json:"documents_seen"`
	Created       int      `json:"created"`
	Updated       int      `json:"updated"`
	Unchanged     int      `json:"unchanged"`
	Removed       int      `json:"removed"`
	Failed        int      `json:"failed"`
	Errors        []string `json:"errors,omitempty"`
	DurationMs    int64    `json:"duration_ms"`
}

type RetrievalResponse struct {
	Results []Citation `json:"results"`
}
