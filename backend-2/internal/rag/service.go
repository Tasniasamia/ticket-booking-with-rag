package rag

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"ticketBooking/internal/config"
	"ticketBooking/internal/httpresponse"
	"ticketBooking/internal/rag/dto"
	"ticketBooking/internal/utils/query"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxQuestionRunes    = 1000
	maxHistoryRunes     = 2000
	maxTitleRunes       = 200
	maxContentRunes     = 200000
	maxSourceURLRunes   = 500
	maxSyncErrors       = 20
	maxRetrievalTopK    = 20
	defaultChunkSize    = 1000
	defaultChunkOverlap = 150
)

type Service struct {
	cfg      config.RagConfig
	repo     Repository
	embedder Embedder
	chat     ChatModel
	limiter  *RateLimiter
	now      func() time.Time
}

func NewService(cfg config.RagConfig, repo Repository, embedder Embedder, chat ChatModel) *Service {
	if cfg.TopK <= 0 {
		cfg.TopK = 6
	}
	if cfg.TopK > maxRetrievalTopK {
		cfg.TopK = maxRetrievalTopK
	}
	if cfg.ChunkSize < 200 {
		cfg.ChunkSize = defaultChunkSize
	}
	if cfg.ChunkOverlap < 0 {
		cfg.ChunkOverlap = 0
	}
	if cfg.ChunkOverlap >= cfg.ChunkSize {
		cfg.ChunkOverlap = cfg.ChunkSize / 5
	}
	if cfg.MinScore < 0 {
		cfg.MinScore = 0
	}
	if cfg.MinScore > 1 {
		cfg.MinScore = 1
	}
	return &Service{
		cfg:      cfg,
		repo:     repo,
		embedder: embedder,
		chat:     chat,
		limiter:  NewRateLimiter(cfg.RateLimitPerMin, time.Minute),
		now:      time.Now,
	}
}

func sanitizeLanguage(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "en"
	}
	if len(s) > 12 {
		return "en"
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return "en"
		}
	}
	return s
}

func sanitizeSourceURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", nil
	}
	if utf8.RuneCountInString(u) > maxSourceURLRunes {
		return "", invalidInput("source_url must be at most %d characters", maxSourceURLRunes)
	}
	if !strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", invalidInput("source_url must start with /, http://, or https://")
	}
	return u, nil
}

func sanitizeHistory(history []dto.ChatHistoryMessage) []dto.ChatHistoryMessage {
	if len(history) == 0 {
		return nil
	}
	out := make([]dto.ChatHistoryMessage, 0, len(history))
	for _, h := range history {
		role := strings.ToLower(strings.TrimSpace(h.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		content := truncateRunes(strings.TrimSpace(h.Content), maxHistoryRunes)
		if content == "" {
			continue
		}
		out = append(out, dto.ChatHistoryMessage{Role: role, Content: content})
	}
	if len(out) > 6 {
		out = out[len(out)-6:]
	}
	return out
}

func noResultsMessage(language string) string {
	if strings.HasPrefix(strings.ToLower(language), "bn") {
		return "দুঃখিত, আমার কাছে এই প্রশ্নের উত্তর দেওয়ার মতো যথেষ্ট তথ্য নেই। অনুগ্রহ করে FAQ দেখুন অথবা সহায়তার জন্য যোগাযোগ করুন।"
	}
	return "Sorry, I could not find enough information about that in the available content. Please check the FAQ or contact support for help."
}

func (s *Service) Status(ctx context.Context) (*dto.StatusResponse, error) {
	docs, indexed, chunks, lastIndexed, err := s.repo.Stats(ctx)
	if err != nil {
		return nil, err
	}
	msg := "RAG is ready."
	if docs == 0 {
		msg = "RAG is ready, but no documents have been indexed yet."
	}
	return &dto.StatusResponse{
		Enabled:             true,
		Configured:          true,
		VectorStore:         s.cfg.VectorStore,
		ChatModel:           s.chat.Model(),
		EmbeddingModel:      s.embedder.Model(),
		EmbeddingDimensions: s.embedder.Dimensions(),
		DocumentCount:       docs,
		IndexedDocuments:    indexed,
		ChunkCount:          chunks,
		LastIndexedAt:       lastIndexed,
		Message:             msg,
	}, nil
}

func (s *Service) Chat(ctx context.Context, req *dto.ChatRequest, clientIP string) (*dto.ChatResponse, error) {
	if req == nil {
		return nil, invalidInput("request body is required")
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		return nil, invalidInput("question is required")
	}
	if utf8.RuneCountInString(question) > maxQuestionRunes {
		return nil, invalidInput("question must be at most %d characters", maxQuestionRunes)
	}
	language := sanitizeLanguage(req.Language)
	history := sanitizeHistory(req.History)

	if allowed, retryAfter := s.limiter.Allow(clientIP); !allowed {
		return nil, &RateLimitError{RetryAfter: retryAfter}
	}

	vectors, err := s.embedder.Embed(ctx, []string{question})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 {
		return nil, &UpstreamError{Op: "embedding", Message: "provider returned an unexpected number of embeddings"}
	}
	results, err := s.repo.Search(ctx, vectors[0], s.cfg.TopK, s.cfg.MinScore)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return &dto.ChatResponse{
			Answer:    noResultsMessage(language),
			Citations: []dto.Citation{},
			Grounded:  false,
			Model:     s.chat.Model(),
		}, nil
	}

	messages, included := BuildPrompt(question, language, history, results, defaultMaxContextChars)
	if len(included) == 0 {
		return &dto.ChatResponse{
			Answer:    noResultsMessage(language),
			Citations: []dto.Citation{},
			Grounded:  false,
			Model:     s.chat.Model(),
		}, nil
	}
	answer, err := s.chat.Complete(ctx, messages)
	if err != nil {
		return nil, err
	}
	citations := make([]dto.Citation, 0, len(included))
	for i, ch := range included {
		citations = append(citations, dto.Citation{
			Index:      i + 1,
			DocumentID: ch.DocumentID,
			Title:      ch.Title,
			SourceType: ch.SourceType,
			SourceURL:  ch.SourceURL,
			Language:   ch.Language,
			Excerpt:    truncateRunes(strings.TrimSpace(ch.Content), 320),
			Score:      math.Round(ch.Score*10000) / 10000,
		})
	}
	return &dto.ChatResponse{
		Answer:    answer,
		Citations: citations,
		Grounded:  true,
		Model:     s.chat.Model(),
	}, nil
}

func toDocumentResponse(doc *Document) *dto.DocumentResponse {
	return &dto.DocumentResponse{
		ID:           doc.ID,
		Title:        doc.Title,
		SourceType:   doc.SourceType,
		SourceID:     doc.SourceID,
		SourceURL:    doc.SourceURL,
		Language:     doc.Language,
		Status:       doc.Status,
		ErrorMessage: doc.ErrorMessage,
		ChunkCount:   doc.ChunkCount,
		ContentHash:  doc.ContentHash,
		CreatedAt:    doc.CreatedAt,
		UpdatedAt:    doc.UpdatedAt,
	}
}

func (s *Service) CreateDocument(ctx context.Context, createdBy *uint, req *dto.CreateDocumentRequest) (*dto.DocumentResponse, error) {
	if req == nil {
		return nil, invalidInput("request body is required")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, invalidInput("title is required")
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return nil, invalidInput("title must be at most %d characters", maxTitleRunes)
	}
	if utf8.RuneCountInString(req.Content) > maxContentRunes {
		return nil, invalidInput("content must be at most %d characters", maxContentRunes)
	}
	content := NormalizeText(req.Content)
	if content == "" {
		return nil, invalidInput("content is required")
	}
	sourceURL, err := sanitizeSourceURL(req.SourceURL)
	if err != nil {
		return nil, err
	}
	doc := &Document{
		SourceKey:   "manual:" + uuid.NewString(),
		Title:       title,
		SourceType:  SourceTypeManual,
		SourceURL:   sourceURL,
		Language:    sanitizeLanguage(req.Language),
		Content:     content,
		ContentHash: hashText(content),
		Status:      StatusPending,
		CreatedBy:   createdBy,
	}
	if err := s.repo.CreateDocument(ctx, doc); err != nil {
		return nil, err
	}
	if err := s.indexDocument(ctx, doc); err != nil {
		return toDocumentResponse(doc), err
	}
	return toDocumentResponse(doc), nil
}

func (s *Service) indexDocument(ctx context.Context, doc *Document) error {
	texts := ChunkText(doc.Content, s.cfg.ChunkSize, s.cfg.ChunkOverlap)
	if len(texts) == 0 {
		err := invalidInput("document has no indexable text")
		s.failDocument(doc, err)
		return err
	}
	vectors, err := s.embedder.Embed(ctx, texts)
	if err != nil {
		s.failDocument(doc, err)
		return err
	}
	if len(vectors) != len(texts) {
		err := &UpstreamError{Op: "embedding", Message: fmt.Sprintf("expected %d embeddings, got %d", len(texts), len(vectors))}
		s.failDocument(doc, err)
		return err
	}
	records := make([]Chunk, len(texts))
	for i, text := range texts {
		records[i] = Chunk{
			ChunkIndex:  i,
			Content:     text,
			ContentHash: hashText(text),
			TokenCount:  EstimateTokens(text),
			Embedding:   vectors[i],
		}
	}
	if err := s.repo.ReplaceChunks(ctx, doc.ID, records); err != nil {
		s.failDocument(doc, err)
		return fmt.Errorf("store chunks: %w", err)
	}
	if err := s.repo.MarkIndexed(ctx, doc.ID, len(records)); err != nil {
		s.failDocument(doc, err)
		return fmt.Errorf("mark document indexed: %w", err)
	}
	doc.Status = StatusIndexed
	doc.ChunkCount = len(records)
	doc.ErrorMessage = ""
	doc.UpdatedAt = s.now()
	return nil
}

func (s *Service) failDocument(doc *Document, cause error) {
	message := truncateRunes(cause.Error(), 500)
	// Use a detached context so a client disconnect does not leave a document
	// stuck in "pending" forever.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.repo.MarkFailed(ctx, doc.ID, message)
	doc.Status = StatusFailed
	doc.ErrorMessage = message
	doc.UpdatedAt = s.now()
}

func (s *Service) ReindexDocument(ctx context.Context, id uint) (*dto.DocumentResponse, error) {
	doc, err := s.repo.GetDocumentByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := s.indexDocument(ctx, doc); err != nil {
		return toDocumentResponse(doc), err
	}
	return toDocumentResponse(doc), nil
}

func (s *Service) DeleteDocument(ctx context.Context, id uint) error {
	if _, err := s.repo.GetDocumentByID(ctx, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := s.repo.DeleteDocument(ctx, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func sanitizeListParams(p query.Params) query.Params {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.Limit < 1 || p.Limit > 100 {
		p.Limit = 10
	}
	switch p.SortBy {
	case "created_at", "updated_at", "title", "status", "chunk_count", "source_type":
	default:
		p.SortBy = "created_at"
	}
	if strings.ToLower(p.SortDir) != "asc" {
		p.SortDir = "desc"
	}
	safeFilters := map[string]interface{}{}
	for _, key := range []string{"status", "source_type", "language"} {
		if v, ok := p.Filters[key]; ok {
			safeFilters[key] = v
		}
	}
	p.Filters = safeFilters
	return p
}

func (s *Service) ListDocuments(ctx context.Context, p query.Params) (*httpresponse.PaginatedData, error) {
	p = sanitizeListParams(p)
	docs, total, err := s.repo.ListDocuments(ctx, p)
	if err != nil {
		return nil, err
	}
	items := make([]*dto.DocumentResponse, 0, len(docs))
	for _, doc := range docs {
		items = append(items, toDocumentResponse(doc))
	}
	return &httpresponse.PaginatedData{
		Docs:           items,
		PaginationMeta: httpresponse.BuildPaginationMeta(total, p.Page, p.Limit),
	}, nil
}

var syncedSourceTypes = map[string]bool{
	SourceTypeEvent: true,
	SourceTypeBlog:  true,
	SourceTypeFAQ:   true,
	SourceTypePage:  true,
	SourceTypeSite:  true,
}

func (s *Service) Sync(ctx context.Context) (*dto.SyncResponse, error) {
	started := s.now()
	sources, err := s.repo.CollectSources(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.ListAllDocuments(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*Document, len(existing))
	for _, doc := range existing {
		byKey[doc.SourceKey] = doc
	}

	resp := &dto.SyncResponse{}
	seen := make(map[string]bool, len(sources))
	recordErr := func(key string, err error) {
		resp.Failed++
		if len(resp.Errors) < maxSyncErrors {
			resp.Errors = append(resp.Errors, fmt.Sprintf("%s: %s", key, truncateRunes(err.Error(), 240)))
		}
	}

	for _, src := range sources {
		content := NormalizeText(src.Content)
		if content == "" || strings.TrimSpace(src.SourceKey) == "" {
			continue
		}
		seen[src.SourceKey] = true
		resp.DocumentsSeen++
		title := strings.TrimSpace(src.Title)
		if title == "" {
			title = src.SourceKey
		}
		title = truncateRunes(title, maxTitleRunes)
		language := sanitizeLanguage(src.Language)
		hash := hashText(content)

		if doc, ok := byKey[src.SourceKey]; ok {
			if doc.ContentHash == hash && doc.Status == StatusIndexed {
				resp.Unchanged++
				continue
			}
			doc.Title = title
			doc.SourceType = src.SourceType
			doc.SourceID = src.SourceID
			doc.SourceURL = src.SourceURL
			doc.Language = language
			doc.Content = content
			doc.ContentHash = hash
			doc.Metadata = src.Metadata
			doc.Status = StatusPending
			doc.ErrorMessage = ""
			if err := s.repo.UpdateDocument(ctx, doc); err != nil {
				recordErr(src.SourceKey, err)
				continue
			}
			if err := s.indexDocument(ctx, doc); err != nil {
				recordErr(src.SourceKey, err)
				continue
			}
			resp.Updated++
			continue
		}

		doc := &Document{
			SourceKey:   src.SourceKey,
			Title:       title,
			SourceType:  src.SourceType,
			SourceID:    src.SourceID,
			SourceURL:   src.SourceURL,
			Language:    language,
			Content:     content,
			ContentHash: hash,
			Metadata:    src.Metadata,
			Status:      StatusPending,
		}
		if err := s.repo.CreateDocument(ctx, doc); err != nil {
			recordErr(src.SourceKey, err)
			continue
		}
		if err := s.indexDocument(ctx, doc); err != nil {
			recordErr(src.SourceKey, err)
			continue
		}
		byKey[src.SourceKey] = doc
		resp.Created++
	}

	// Reconcile: remove synced documents whose source disappeared or became
	// unapproved/inactive. Manual uploads are never removed by sync.
	for _, doc := range existing {
		if !syncedSourceTypes[doc.SourceType] || seen[doc.SourceKey] {
			continue
		}
		if err := s.repo.DeleteDocument(ctx, doc.ID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return resp, fmt.Errorf("remove stale document %d: %w", doc.ID, err)
		}
		resp.Removed++
	}

	resp.DurationMs = s.now().Sub(started).Milliseconds()
	return resp, nil
}

func (s *Service) TestRetrieval(ctx context.Context, req *dto.RetrievalRequest) (*dto.RetrievalResponse, error) {
	if req == nil {
		return nil, invalidInput("request body is required")
	}
	text := strings.TrimSpace(req.Query)
	if text == "" {
		return nil, invalidInput("query is required")
	}
	if utf8.RuneCountInString(text) > maxQuestionRunes {
		return nil, invalidInput("query must be at most %d characters", maxQuestionRunes)
	}
	topK := req.TopK
	if topK <= 0 {
		topK = s.cfg.TopK
	}
	if topK > maxRetrievalTopK {
		topK = maxRetrievalTopK
	}
	vectors, err := s.embedder.Embed(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 {
		return nil, &UpstreamError{Op: "embedding", Message: "provider returned an unexpected number of embeddings"}
	}
	results, err := s.repo.Search(ctx, vectors[0], topK, s.cfg.MinScore)
	if err != nil {
		return nil, err
	}
	out := make([]dto.Citation, 0, len(results))
	for i, ch := range results {
		out = append(out, dto.Citation{
			Index:      i + 1,
			DocumentID: ch.DocumentID,
			Title:      ch.Title,
			SourceType: ch.SourceType,
			SourceURL:  ch.SourceURL,
			Language:   ch.Language,
			Excerpt:    truncateRunes(strings.TrimSpace(ch.Content), 320),
			Score:      math.Round(ch.Score*10000) / 10000,
		})
	}
	return &dto.RetrievalResponse{Results: out}, nil
}
