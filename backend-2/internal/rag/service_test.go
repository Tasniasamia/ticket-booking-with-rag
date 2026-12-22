package rag

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"ticketBooking/internal/config"
	"ticketBooking/internal/rag/dto"
	"ticketBooking/internal/utils/query"

	"gorm.io/gorm"
)

type fakeRepo struct {
	mu            sync.Mutex
	docs          map[uint]*Document
	chunks        map[uint][]Chunk
	nextID        uint
	sources       []SourceDocument
	searchResults []RetrievedChunk
	searchErr     error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{docs: map[uint]*Document{}, chunks: map[uint][]Chunk{}, nextID: 1}
}

func (f *fakeRepo) CreateDocument(_ context.Context, doc *Document) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	doc.ID = f.nextID
	f.nextID++
	now := time.Now()
	doc.CreatedAt, doc.UpdatedAt = now, now
	c := *doc
	f.docs[doc.ID] = &c
	return nil
}

func (f *fakeRepo) UpdateDocument(_ context.Context, doc *Document) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.docs[doc.ID]; !ok {
		return gorm.ErrRecordNotFound
	}
	doc.UpdatedAt = time.Now()
	c := *doc
	f.docs[doc.ID] = &c
	return nil
}

func (f *fakeRepo) GetDocumentByID(_ context.Context, id uint) (*Document, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	doc, ok := f.docs[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	c := *doc
	return &c, nil
}

func (f *fakeRepo) GetDocumentBySourceKey(_ context.Context, key string) (*Document, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, doc := range f.docs {
		if doc.SourceKey == key {
			c := *doc
			return &c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeRepo) ListDocuments(_ context.Context, p query.Params) ([]*Document, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*Document, 0, len(f.docs))
	for _, doc := range f.docs {
		match := true
		for k, v := range p.Filters {
			switch k {
			case "status":
				match = match && doc.Status == v
			case "source_type":
				match = match && doc.SourceType == v
			case "language":
				match = match && doc.Language == v
			}
		}
		if p.Search != "" && !strings.Contains(strings.ToLower(doc.Title), strings.ToLower(p.Search)) {
			match = false
		}
		if match {
			c := *doc
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	total := int64(len(out))
	return out, total, nil
}

func (f *fakeRepo) ListAllDocuments(_ context.Context) ([]*Document, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*Document, 0, len(f.docs))
	for _, doc := range f.docs {
		c := *doc
		out = append(out, &c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f *fakeRepo) DeleteDocument(_ context.Context, id uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.docs[id]; !ok {
		return gorm.ErrRecordNotFound
	}
	delete(f.docs, id)
	delete(f.chunks, id)
	return nil
}

func (f *fakeRepo) ReplaceChunks(_ context.Context, docID uint, chunks []Chunk) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]Chunk, len(chunks))
	copy(cp, chunks)
	f.chunks[docID] = cp
	return nil
}

func (f *fakeRepo) MarkIndexed(_ context.Context, docID uint, chunkCount int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	doc, ok := f.docs[docID]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	doc.Status = StatusIndexed
	doc.ChunkCount = chunkCount
	doc.ErrorMessage = ""
	doc.UpdatedAt = time.Now()
	return nil
}

func (f *fakeRepo) MarkFailed(_ context.Context, docID uint, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	doc, ok := f.docs[docID]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	doc.Status = StatusFailed
	doc.ErrorMessage = message
	return nil
}

func (f *fakeRepo) Search(_ context.Context, _ []float32, topK int, minScore float64) ([]RetrievedChunk, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	out := make([]RetrievedChunk, 0, len(f.searchResults))
	for _, r := range f.searchResults {
		if r.Score >= minScore {
			out = append(out, r)
		}
	}
	if len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}

func (f *fakeRepo) Stats(_ context.Context) (int64, int64, int64, *time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var indexed, chunks int64
	var last *time.Time
	for id, doc := range f.docs {
		if doc.Status == StatusIndexed {
			indexed++
			t := doc.UpdatedAt
			if last == nil || t.After(*last) {
				last = &t
			}
		}
		chunks += int64(len(f.chunks[id]))
	}
	return int64(len(f.docs)), indexed, chunks, last, nil
}

func (f *fakeRepo) CollectSources(_ context.Context) ([]SourceDocument, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]SourceDocument, len(f.sources))
	copy(out, f.sources)
	return out, nil
}

type fakeEmbedder struct {
	dims  int
	err   error
	calls int
}

func (f *fakeEmbedder) Embed(_ context.Context, inputs []string) ([][]float32, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]float32, len(inputs))
	for i := range inputs {
		v := make([]float32, f.dims)
		if f.dims > 0 {
			v[0] = 1
		}
		out[i] = v
	}
	return out, nil
}
func (f *fakeEmbedder) Model() string   { return "fake-embed" }
func (f *fakeEmbedder) Dimensions() int { return f.dims }

type fakeChat struct {
	answer       string
	err          error
	calls        int
	lastMessages []ChatMessage
}

func (f *fakeChat) Complete(_ context.Context, messages []ChatMessage) (string, error) {
	f.calls++
	f.lastMessages = append([]ChatMessage(nil), messages...)
	if f.err != nil {
		return "", f.err
	}
	return f.answer, nil
}
func (f *fakeChat) Model() string { return "fake-chat" }

func testRagConfig() config.RagConfig {
	return config.RagConfig{
		Enabled: true, VectorStore: VectorStoreJSONB,
		LLMProvider: "openrouter", LLMModel: "fake-chat",
		EmbeddingProvider: "openrouter", EmbeddingModel: "fake-embed", EmbeddingDimensions: 3,
		TopK: 3, MinScore: 0.2, ChunkSize: 300, ChunkOverlap: 50, RateLimitPerMin: 10,
	}
}

func newTestService(repo Repository, emb Embedder, chat ChatModel) *Service {
	return NewService(testRagConfig(), repo, emb, chat)
}

func TestServiceChatGrounded(t *testing.T) {
	repo := newFakeRepo()
	repo.searchResults = []RetrievedChunk{
		{ChunkID: 1, DocumentID: 9, Title: "Refund policy", SourceType: SourceTypeFAQ, SourceURL: "/faq", Language: "en", Content: "Refunds are available up to 48 hours before the event.", Score: 0.9},
	}
	emb := &fakeEmbedder{dims: 3}
	chat := &fakeChat{answer: "You can request a refund up to 48 hours before the event [1]."}
	svc := newTestService(repo, emb, chat)

	res, err := svc.Chat(context.Background(), &dto.ChatRequest{Question: "What is the refund policy?", Language: "en"}, "1.2.3.4")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if !res.Grounded || len(res.Citations) != 1 || res.Citations[0].Title != "Refund policy" || res.Citations[0].Index != 1 {
		t.Fatalf("unexpected response: %+v", res)
	}
	if emb.calls != 1 || chat.calls != 1 {
		t.Fatalf("expected one embed and one chat call, got embed=%d chat=%d", emb.calls, chat.calls)
	}
	if len(chat.lastMessages) != 2 || !strings.Contains(chat.lastMessages[1].Content, "[1] Source: Refund policy") {
		t.Fatalf("retrieved context was not passed to the chat model: %+v", chat.lastMessages)
	}
}

func TestServiceChatNoResultsSkipsLLM(t *testing.T) {
	repo := newFakeRepo()
	emb := &fakeEmbedder{dims: 3}
	chat := &fakeChat{answer: "should not be used"}
	svc := newTestService(repo, emb, chat)

	res, err := svc.Chat(context.Background(), &dto.ChatRequest{Question: "Tell me about Mars"}, "ip")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if res.Grounded || len(res.Citations) != 0 || !strings.Contains(strings.ToLower(res.Answer), "could not find") {
		t.Fatalf("unexpected no-result response: %+v", res)
	}
	if chat.calls != 0 {
		t.Fatalf("LLM should not be called without retrieved context, calls=%d", chat.calls)
	}
}

func TestServiceChatRateLimited(t *testing.T) {
	cfg := testRagConfig()
	cfg.RateLimitPerMin = 1
	repo := newFakeRepo()
	repo.searchResults = []RetrievedChunk{{DocumentID: 1, Title: "T", Content: "C", Score: 0.9}}
	svc := NewService(cfg, repo, &fakeEmbedder{dims: 3}, &fakeChat{answer: "A"})

	if _, err := svc.Chat(context.Background(), &dto.ChatRequest{Question: "one"}, "ip"); err != nil {
		t.Fatalf("first request: %v", err)
	}
	_, err := svc.Chat(context.Background(), &dto.ChatRequest{Question: "two"}, "ip")
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
	var rateErr *RateLimitError
	if !errors.As(err, &rateErr) || rateErr.RetryAfter <= 0 {
		t.Fatalf("expected retry-after details, got %#v", err)
	}
}

func TestServiceChatValidation(t *testing.T) {
	svc := newTestService(newFakeRepo(), &fakeEmbedder{dims: 3}, &fakeChat{answer: "A"})
	cases := []*dto.ChatRequest{
		nil,
		{Question: "   "},
		{Question: strings.Repeat("x", 1001)},
	}
	for _, req := range cases {
		if _, err := svc.Chat(context.Background(), req, "ip"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected invalid input for %+v, got %v", req, err)
		}
	}
}

func TestServiceCreateReindexDeleteDocument(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(repo, &fakeEmbedder{dims: 3}, &fakeChat{answer: "A"})
	userID := uint(7)
	content := strings.Repeat("TicketBooking help article sentence for chunking. ", 20)
	doc, err := svc.CreateDocument(context.Background(), &userID, &dto.CreateDocumentRequest{
		Title: "Help article", Content: content, Language: "EN", SourceURL: "/help/article",
	})
	if err != nil {
		t.Fatalf("CreateDocument: %v", err)
	}
	if doc.Status != StatusIndexed || doc.ChunkCount < 2 || doc.Language != "en" || doc.SourceType != SourceTypeManual {
		t.Fatalf("unexpected document: %+v", doc)
	}
	if len(repo.chunks[doc.ID]) != doc.ChunkCount {
		t.Fatalf("chunks were not stored")
	}
	if _, err := svc.ReindexDocument(context.Background(), doc.ID); err != nil {
		t.Fatalf("ReindexDocument: %v", err)
	}
	if err := svc.DeleteDocument(context.Background(), doc.ID); err != nil {
		t.Fatalf("DeleteDocument: %v", err)
	}
	if err := svc.DeleteDocument(context.Background(), doc.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found on second delete, got %v", err)
	}
	if _, err := svc.ReindexDocument(context.Background(), 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found on reindex, got %v", err)
	}
}

func TestServiceCreateDocumentValidation(t *testing.T) {
	svc := newTestService(newFakeRepo(), &fakeEmbedder{dims: 3}, &fakeChat{answer: "A"})
	cases := []*dto.CreateDocumentRequest{
		nil,
		{Title: "", Content: "body"},
		{Title: "T", Content: "   "},
		{Title: "T", Content: "body", SourceURL: "javascript:alert(1)"},
		{Title: strings.Repeat("t", 201), Content: "body"},
	}
	for _, req := range cases {
		if _, err := svc.CreateDocument(context.Background(), nil, req); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected invalid input for %+v, got %v", req, err)
		}
	}
}

func TestServiceCreateDocumentMarksFailure(t *testing.T) {
	repo := newFakeRepo()
	emb := &fakeEmbedder{dims: 3, err: &UpstreamError{Op: "embedding", StatusCode: 500, Message: "boom"}}
	svc := newTestService(repo, emb, &fakeChat{answer: "A"})
	doc, err := svc.CreateDocument(context.Background(), nil, &dto.CreateDocumentRequest{Title: "T", Content: "Some content"})
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("expected upstream error, got %v", err)
	}
	if doc == nil || doc.Status != StatusFailed || doc.ErrorMessage == "" {
		t.Fatalf("expected failed document response, got %+v", doc)
	}
	stored, _ := repo.GetDocumentByID(context.Background(), doc.ID)
	if stored == nil || stored.Status != StatusFailed {
		t.Fatalf("document should be persisted as failed, got %+v", stored)
	}
}

func TestServiceSyncLifecycle(t *testing.T) {
	repo := newFakeRepo()
	repo.sources = []SourceDocument{
		{SourceKey: "faq:1:en", Title: "Refund", SourceType: SourceTypeFAQ, SourceURL: "/faq", Language: "en", Content: "Refunds are available up to 48 hours before the event."},
		{SourceKey: "event:2:en", Title: "Summer Fest", SourceType: SourceTypeEvent, SourceURL: "/events/2", Language: "en", Content: "Summer Fest is on 12 December in Dhaka."},
	}
	svc := newTestService(repo, &fakeEmbedder{dims: 3}, &fakeChat{answer: "A"})

	first, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if first.Created != 2 || first.Updated != 0 || first.Unchanged != 0 || first.Removed != 0 || first.Failed != 0 {
		t.Fatalf("unexpected first sync: %+v", first)
	}

	second, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if second.Created != 0 || second.Updated != 0 || second.Unchanged != 2 {
		t.Fatalf("unexpected second sync: %+v", second)
	}

	manual, err := svc.CreateDocument(context.Background(), nil, &dto.CreateDocumentRequest{Title: "Manual", Content: "Manual policy content"})
	if err != nil {
		t.Fatalf("create manual: %v", err)
	}

	repo.sources[1].Content = "Summer Fest has moved to 14 December in Dhaka."
	third, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("third sync: %v", err)
	}
	if third.Created != 0 || third.Updated != 1 || third.Unchanged != 1 || third.Removed != 0 {
		t.Fatalf("unexpected third sync: %+v", third)
	}

	repo.sources = repo.sources[:1]
	fourth, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("fourth sync: %v", err)
	}
	if fourth.Removed != 1 || fourth.Unchanged != 1 {
		t.Fatalf("unexpected fourth sync: %+v", fourth)
	}
	docs, _ := repo.ListAllDocuments(context.Background())
	if len(docs) != 2 {
		t.Fatalf("expected faq + manual to remain, got %d docs", len(docs))
	}
	foundManual := false
	for _, d := range docs {
		if d.ID == manual.ID {
			foundManual = true
		}
	}
	if !foundManual {
		t.Fatal("manual document must survive sync reconciliation")
	}
}

func TestServiceSyncRecordsFailures(t *testing.T) {
	repo := newFakeRepo()
	repo.sources = []SourceDocument{{SourceKey: "faq:1:en", Title: "Q", SourceType: SourceTypeFAQ, Language: "en", Content: "A"}}
	svc := newTestService(repo, &fakeEmbedder{dims: 3, err: &UpstreamError{Op: "embedding", Message: "down"}}, &fakeChat{answer: "A"})
	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Failed != 1 || res.Created != 0 || len(res.Errors) != 1 {
		t.Fatalf("unexpected sync failure result: %+v", res)
	}
	doc, _ := repo.GetDocumentBySourceKey(context.Background(), "faq:1:en")
	if doc == nil || doc.Status != StatusFailed {
		t.Fatalf("expected failed doc to remain for retry, got %+v", doc)
	}
}

func TestServiceListDocumentsSanitizesParams(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(repo, &fakeEmbedder{dims: 3}, &fakeChat{answer: "A"})
	_, _ = svc.CreateDocument(context.Background(), nil, &dto.CreateDocumentRequest{Title: "A", Content: "alpha"})
	_, _ = svc.CreateDocument(context.Background(), nil, &dto.CreateDocumentRequest{Title: "B", Content: "beta"})
	page, err := svc.ListDocuments(context.Background(), query.Params{
		Page: 0, Limit: 500, SortBy: "id; DROP TABLE rag_documents", SortDir: "sideways",
		Filters: map[string]interface{}{"source_type": SourceTypeManual, "evil": "1"},
	})
	if err != nil {
		t.Fatalf("ListDocuments: %v", err)
	}
	if len(page.Docs.([]*dto.DocumentResponse)) != 2 {
		t.Fatalf("expected 2 docs, got %d", len(page.Docs.([]*dto.DocumentResponse)))
	}
	if page.PaginationMeta.Limit != 10 {
		t.Fatalf("limit should be clamped to 10, got %d", page.PaginationMeta.Limit)
	}
}

func TestServiceTestRetrieval(t *testing.T) {
	repo := newFakeRepo()
	repo.searchResults = []RetrievedChunk{{DocumentID: 1, Title: "T", Content: "C", Score: 0.87654}}
	svc := newTestService(repo, &fakeEmbedder{dims: 3}, &fakeChat{answer: "A"})
	res, err := svc.TestRetrieval(context.Background(), &dto.RetrievalRequest{Query: "hello", TopK: 100})
	if err != nil {
		t.Fatalf("TestRetrieval: %v", err)
	}
	if len(res.Results) != 1 || res.Results[0].Score != 0.8765 {
		t.Fatalf("unexpected retrieval response: %+v", res)
	}
	if _, err := svc.TestRetrieval(context.Background(), &dto.RetrievalRequest{Query: " "}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input, got %v", err)
	}
}
