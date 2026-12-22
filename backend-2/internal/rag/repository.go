package rag

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"ticketBooking/internal/config"
	"ticketBooking/internal/utils/query"

	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	VectorStorePgvector = "pgvector"
	VectorStoreJSONB    = "jsonb"
)

// Migrate creates only the new RAG tables. Existing tables are never altered.
// It returns the effective vector store actually used. If pgvector cannot be
// enabled (missing extension / permissions), it automatically falls back to
// jsonb so RAG stays usable and the rest of the app is unaffected.
func Migrate(db *gorm.DB, cfg config.RagConfig) (string, error) {
	store := strings.ToLower(strings.TrimSpace(cfg.VectorStore))
	if store != VectorStorePgvector && store != VectorStoreJSONB {
		return "", fmt.Errorf("unsupported RAG_VECTOR_STORE %q (use pgvector or jsonb)", cfg.VectorStore)
	}

	if store == VectorStorePgvector {
		if cfg.EmbeddingDimensions <= 0 {
			return "", errors.New("RAG_EMBEDDING_DIMENSIONS must be greater than zero for pgvector")
		}
		if err := db.Exec("CREATE EXTENSION IF NOT EXISTS vector").Error; err != nil {
			log.Printf("[RAG] pgvector extension unavailable (%v); falling back to jsonb store", err)
			store = VectorStoreJSONB
		}
	}

	if err := db.AutoMigrate(&Document{}, &Chunk{}); err != nil {
		return "", fmt.Errorf("could not migrate RAG tables: %w", err)
	}

	if store == VectorStorePgvector {
		colSQL := fmt.Sprintf("ALTER TABLE rag_chunks ADD COLUMN IF NOT EXISTS embedding_vec vector(%d)", cfg.EmbeddingDimensions)
		if err := db.Exec(colSQL).Error; err != nil {
			log.Printf("[RAG] could not add embedding_vec column (%v); falling back to jsonb store", err)
			store = VectorStoreJSONB
			return store, nil
		}
		indexSQL := "CREATE INDEX IF NOT EXISTS idx_rag_chunks_embedding_vec ON rag_chunks USING hnsw (embedding_vec vector_cosine_ops)"
		if err := db.Exec(indexSQL).Error; err != nil {
			// Search still works without an ANN index (sequential scan), so this
			// is a performance warning rather than a startup failure.
			log.Printf("[RAG] warning: HNSW index was not created: %v", err)
		}
	}
	return store, nil
}

type Repository interface {
	CreateDocument(ctx context.Context, doc *Document) error
	UpdateDocument(ctx context.Context, doc *Document) error
	GetDocumentByID(ctx context.Context, id uint) (*Document, error)
	GetDocumentBySourceKey(ctx context.Context, key string) (*Document, error)
	ListDocuments(ctx context.Context, p query.Params) ([]*Document, int64, error)
	ListAllDocuments(ctx context.Context) ([]*Document, error)
	DeleteDocument(ctx context.Context, id uint) error
	ReplaceChunks(ctx context.Context, docID uint, chunks []Chunk) error
	MarkIndexed(ctx context.Context, docID uint, chunkCount int) error
	MarkFailed(ctx context.Context, docID uint, message string) error
	Search(ctx context.Context, embedding []float32, topK int, minScore float64) ([]RetrievedChunk, error)
	Stats(ctx context.Context) (documents, indexed, chunks int64, lastIndexed *time.Time, err error)
	CollectSources(ctx context.Context) ([]SourceDocument, error)
}

type repository struct {
	db          *gorm.DB
	vectorStore string
	dimensions  int
}

func NewRepository(db *gorm.DB, cfg config.RagConfig) Repository {
	store := strings.ToLower(strings.TrimSpace(cfg.VectorStore))
	if store != VectorStorePgvector && store != VectorStoreJSONB {
		store = VectorStorePgvector
	}
	return &repository{db: db, vectorStore: store, dimensions: cfg.EmbeddingDimensions}
}

func (r *repository) CreateDocument(ctx context.Context, doc *Document) error {
	return r.db.WithContext(ctx).Create(doc).Error
}

func (r *repository) UpdateDocument(ctx context.Context, doc *Document) error {
	return r.db.WithContext(ctx).Save(doc).Error
}

func (r *repository) GetDocumentByID(ctx context.Context, id uint) (*Document, error) {
	var doc Document
	if err := r.db.WithContext(ctx).First(&doc, id).Error; err != nil {
		return nil, err
	}
	return &doc, nil
}

func (r *repository) GetDocumentBySourceKey(ctx context.Context, key string) (*Document, error) {
	var doc Document
	if err := r.db.WithContext(ctx).Where("source_key = ?", key).First(&doc).Error; err != nil {
		return nil, err
	}
	return &doc, nil
}

func (r *repository) ListDocuments(ctx context.Context, p query.Params) ([]*Document, int64, error) {
	var docs []*Document
	var total int64
	db := r.db.WithContext(ctx).Model(&Document{})
	db = query.Apply(db, p, []string{"title", "source_type", "source_url"}, nil, nil, nil, nil)
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	db = query.Paginate(db, p)
	if err := db.Find(&docs).Error; err != nil {
		return nil, 0, err
	}
	return docs, total, nil
}

func (r *repository) ListAllDocuments(ctx context.Context) ([]*Document, error) {
	var docs []*Document
	if err := r.db.WithContext(ctx).Order("id ASC").Find(&docs).Error; err != nil {
		return nil, err
	}
	return docs, nil
}

func (r *repository) DeleteDocument(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("document_id = ?", id).Delete(&Chunk{}).Error; err != nil {
			return err
		}
		res := tx.Delete(&Document{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (r *repository) ReplaceChunks(ctx context.Context, docID uint, chunks []Chunk) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("document_id = ?", docID).Delete(&Chunk{}).Error; err != nil {
			return err
		}
		for _, chunk := range chunks {
			if len(chunk.Embedding) != r.dimensions {
				return fmt.Errorf("chunk %d has %d dimensions, expected %d", chunk.ChunkIndex, len(chunk.Embedding), r.dimensions)
			}
			if r.vectorStore == VectorStorePgvector {
				vec := formatVector(chunk.Embedding)
				err := tx.Exec(
					`INSERT INTO rag_chunks (document_id, chunk_index, content, content_hash, token_count, embedding_vec, created_at)
					 VALUES (?, ?, ?, ?, ?, ?::vector, NOW())`,
					docID, chunk.ChunkIndex, chunk.Content, chunk.ContentHash, chunk.TokenCount, vec,
				).Error
				if err != nil {
					return err
				}
				continue
			}

			encoded, err := json.Marshal(chunk.Embedding)
			if err != nil {
				return fmt.Errorf("encode embedding: %w", err)
			}
			c := Chunk{
				DocumentID:    docID,
				ChunkIndex:    chunk.ChunkIndex,
				Content:       chunk.Content,
				ContentHash:   chunk.ContentHash,
				TokenCount:    chunk.TokenCount,
				EmbeddingJSON: datatypes.JSON(encoded),
			}
			if err := tx.Create(&c).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *repository) MarkIndexed(ctx context.Context, docID uint, chunkCount int) error {
	return r.db.WithContext(ctx).Model(&Document{}).Where("id = ?", docID).Updates(map[string]any{
		"status":        StatusIndexed,
		"chunk_count":   chunkCount,
		"error_message": "",
	}).Error
}

func (r *repository) MarkFailed(ctx context.Context, docID uint, message string) error {
	return r.db.WithContext(ctx).Model(&Document{}).Where("id = ?", docID).Updates(map[string]any{
		"status":        StatusFailed,
		"error_message": truncateRunes(message, 500),
	}).Error
}

type retrievedRow struct {
	ChunkID    uint    `gorm:"column:chunk_id"`
	DocumentID uint    `gorm:"column:document_id"`
	ChunkIndex int     `gorm:"column:chunk_index"`
	Content    string  `gorm:"column:content"`
	Title      string  `gorm:"column:title"`
	SourceType string  `gorm:"column:source_type"`
	SourceURL  string  `gorm:"column:source_url"`
	Language   string  `gorm:"column:language"`
	Score      float64 `gorm:"column:score"`
}

type jsonChunkRow struct {
	ChunkID       uint   `gorm:"column:chunk_id"`
	DocumentID    uint   `gorm:"column:document_id"`
	ChunkIndex    int    `gorm:"column:chunk_index"`
	Content       string `gorm:"column:content"`
	Title         string `gorm:"column:title"`
	SourceType    string `gorm:"column:source_type"`
	SourceURL     string `gorm:"column:source_url"`
	Language      string `gorm:"column:language"`
	EmbeddingJSON []byte `gorm:"column:embedding_json"`
}

func (r *repository) Search(ctx context.Context, embedding []float32, topK int, minScore float64) ([]RetrievedChunk, error) {
	if len(embedding) != r.dimensions {
		return nil, fmt.Errorf("query embedding has %d dimensions, expected %d", len(embedding), r.dimensions)
	}
	if topK <= 0 {
		topK = 6
	}
	if r.vectorStore == VectorStoreJSONB {
		return r.searchJSONB(ctx, embedding, topK, minScore)
	}

	vec := formatVector(embedding)
	var rows []retrievedRow
	// Filter by min_score in SQL so LIMIT returns useful matches, not low-score noise.
	err := r.db.WithContext(ctx).Raw(`
		SELECT c.id AS chunk_id, c.document_id, c.chunk_index, c.content,
		       d.title, d.source_type, d.source_url, d.language,
		       (1 - (c.embedding_vec <=> ?::vector)) AS score
		FROM rag_chunks c
		JOIN rag_documents d ON d.id = c.document_id
		WHERE d.status = ? AND c.embedding_vec IS NOT NULL
		  AND (1 - (c.embedding_vec <=> ?::vector)) >= ?
		ORDER BY c.embedding_vec <=> ?::vector
		LIMIT ?`, vec, StatusIndexed, vec, minScore, vec, topK).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	results := make([]RetrievedChunk, 0, len(rows))
	for _, row := range rows {
		results = append(results, RetrievedChunk{
			ChunkID: row.ChunkID, DocumentID: row.DocumentID, ChunkIndex: row.ChunkIndex,
			Content: row.Content, Title: row.Title, SourceType: row.SourceType,
			SourceURL: row.SourceURL, Language: row.Language, Score: row.Score,
		})
	}
	return results, nil
}

func (r *repository) searchJSONB(ctx context.Context, embedding []float32, topK int, minScore float64) ([]RetrievedChunk, error) {
	// Exact in-Go cosine search. Suitable for small corpora and local tests;
	// pgvector is the recommended production store.
	var rows []jsonChunkRow
	err := r.db.WithContext(ctx).Raw(`
		SELECT c.id AS chunk_id, c.document_id, c.chunk_index, c.content, c.embedding_json,
		       d.title, d.source_type, d.source_url, d.language
		FROM rag_chunks c
		JOIN rag_documents d ON d.id = c.document_id
		WHERE d.status = ? AND c.embedding_json IS NOT NULL
		ORDER BY c.id ASC
		LIMIT 5000`, StatusIndexed).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	results := make([]RetrievedChunk, 0, len(rows))
	for _, row := range rows {
		var vec []float32
		if err := json.Unmarshal(row.EmbeddingJSON, &vec); err != nil || len(vec) != len(embedding) {
			continue
		}
		score := cosineSimilarity(embedding, vec)
		if score < minScore {
			continue
		}
		results = append(results, RetrievedChunk{
			ChunkID: row.ChunkID, DocumentID: row.DocumentID, ChunkIndex: row.ChunkIndex,
			Content: row.Content, Title: row.Title, SourceType: row.SourceType,
			SourceURL: row.SourceURL, Language: row.Language, Score: score,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	if len(results) > topK {
		results = results[:topK]
	}
	return results, nil
}

func (r *repository) Stats(ctx context.Context) (int64, int64, int64, *time.Time, error) {
	db := r.db.WithContext(ctx)
	var documents, indexed, chunks int64
	if err := db.Model(&Document{}).Count(&documents).Error; err != nil {
		return 0, 0, 0, nil, err
	}
	if err := db.Model(&Document{}).Where("status = ?", StatusIndexed).Count(&indexed).Error; err != nil {
		return 0, 0, 0, nil, err
	}
	if err := db.Model(&Chunk{}).Count(&chunks).Error; err != nil {
		return 0, 0, 0, nil, err
	}
	var last sql.NullTime
	if err := db.Raw("SELECT MAX(updated_at) FROM rag_documents WHERE status = ?", StatusIndexed).Scan(&last).Error; err != nil {
		return 0, 0, 0, nil, err
	}
	var lastIndexed *time.Time
	if last.Valid {
		t := last.Time
		lastIndexed = &t
	}
	return documents, indexed, chunks, lastIndexed, nil
}

func formatVector(v []float32) string {
	var b strings.Builder
	b.Grow(len(v) * 10)
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

func cosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		av := float64(a[i])
		bv := float64(b[i])
		dot += av * bv
		normA += av * av
		normB += bv * bv
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
