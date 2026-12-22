package rag

import (
	"time"

	"gorm.io/datatypes"
)

const (
	StatusPending = "pending"
	StatusIndexed = "indexed"
	StatusFailed  = "failed"

	SourceTypeManual = "manual"
	SourceTypeEvent  = "event"
	SourceTypeBlog   = "blog"
	SourceTypeFAQ    = "faq"
	SourceTypePage   = "page"
	SourceTypeSite   = "site"
)

// Document is one indexable knowledge item. A document may be a manual upload,
// or a read-only snapshot of an existing public entity (event, blog, FAQ, page).
type Document struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	SourceKey    string         `gorm:"type:varchar(160);not null;uniqueIndex" json:"-"`
	Title        string         `gorm:"type:varchar(255);not null" json:"title"`
	SourceType   string         `gorm:"type:varchar(30);not null;index" json:"source_type"`
	SourceID     *uint          `gorm:"index" json:"source_id,omitempty"`
	SourceURL    string         `gorm:"type:varchar(500)" json:"source_url"`
	Language     string         `gorm:"type:varchar(20);not null;default:'en'" json:"language"`
	Content      string         `gorm:"type:text;not null" json:"-"`
	ContentHash  string         `gorm:"type:varchar(64);not null;index" json:"content_hash"`
	Status       string         `gorm:"type:varchar(20);not null;default:'pending';index" json:"status"`
	ErrorMessage string         `gorm:"type:text" json:"error_message,omitempty"`
	ChunkCount   int            `gorm:"not null;default:0" json:"chunk_count"`
	Metadata     datatypes.JSON `gorm:"type:jsonb" json:"metadata,omitempty"`
	CreatedBy    *uint          `json:"created_by,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

func (Document) TableName() string { return "rag_documents" }

// Chunk is a retrievable piece of a Document.
// EmbeddingJSON is used when RAG_VECTOR_STORE=jsonb. When pgvector is selected,
// Migrate adds a nullable embedding_vec vector(N) column and that column is used.
type Chunk struct {
	ID            uint           `gorm:"primaryKey"`
	DocumentID    uint           `gorm:"not null;index;uniqueIndex:idx_rag_chunks_doc_seq"`
	ChunkIndex    int            `gorm:"not null;uniqueIndex:idx_rag_chunks_doc_seq"`
	Content       string         `gorm:"type:text;not null"`
	ContentHash   string         `gorm:"type:varchar(64);not null"`
	TokenCount    int            `gorm:"not null;default:0"`
	EmbeddingJSON datatypes.JSON `gorm:"type:jsonb"`
	CreatedAt     time.Time
	Embedding     []float32 `gorm:"-" json:"-"`
}

func (Chunk) TableName() string { return "rag_chunks" }

// SourceDocument is a read-only snapshot produced by a source collector.
type SourceDocument struct {
	SourceKey  string
	Title      string
	SourceType string
	SourceID   *uint
	SourceURL  string
	Language   string
	Content    string
	Metadata   datatypes.JSON
}

// RetrievedChunk is one ranked search result.
type RetrievedChunk struct {
	ChunkID    uint
	DocumentID uint
	ChunkIndex int
	Content    string
	Title      string
	SourceType string
	SourceURL  string
	Language   string
	Score      float64
}
