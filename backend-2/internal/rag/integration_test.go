package rag

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	"ticketBooking/internal/config"
	"ticketBooking/internal/rag/dto"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// hashEmbedder is a deterministic bag-of-words embedder used only by the local
// integration test, so the repository/search code can be tested without a live
// embedding provider.
type hashEmbedder struct{ dims int }

func (h hashEmbedder) Embed(_ context.Context, inputs []string) ([][]float32, error) {
	out := make([][]float32, len(inputs))
	for i, text := range inputs {
		v := make([]float32, h.dims)
		words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		for _, w := range words {
			if len([]rune(w)) < 2 {
				continue
			}
			hsh := fnv.New32a()
			_, _ = hsh.Write([]byte(w))
			v[int(hsh.Sum32())%h.dims] += 1
		}
		var norm float64
		for _, x := range v {
			norm += float64(x * x)
		}
		if norm > 0 {
			for j := range v {
				v[j] = float32(float64(v[j]) / sqrt(norm))
			}
		}
		out[i] = v
	}
	return out, nil
}

func (h hashEmbedder) Model() string   { return "hash-embed" }
func (h hashEmbedder) Dimensions() int { return h.dims }

func sqrt(x float64) float64 {
	// Newton's method; avoids importing math just for the test helper.
	z := x
	if z == 0 {
		return 0
	}
	for i := 0; i < 20; i++ {
		z -= (z*z - x) / (2 * z)
	}
	return z
}

func integrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("RAG_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("RAG_TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	// This is a dedicated, disposable test database. Only test tables are dropped.
	drop := `DROP TABLE IF EXISTS rag_chunks, rag_documents, events, blogs, faqs, page_settings, settings CASCADE`
	if err := db.Exec(drop).Error; err != nil {
		t.Fatalf("drop test tables: %v", err)
	}

	ddl := []string{
		`CREATE TABLE events (
			id bigserial PRIMARY KEY, title jsonb, description jsonb, location jsonb,
			starts_at timestamptz, price integer, currency varchar(10), status varchar(20), deleted_at timestamptz
		)`,
		`CREATE TABLE blogs (
			id bigserial PRIMARY KEY, title jsonb, short_description jsonb, long_description jsonb,
			slug varchar(255), status varchar(20), created_at timestamptz DEFAULT now(), deleted_at timestamptz
		)`,
		`CREATE TABLE faqs (
			id bigserial PRIMARY KEY, question text, answer text, is_active boolean DEFAULT true,
			sort_order integer DEFAULT 0, created_at timestamptz DEFAULT now(), deleted_at timestamptz
		)`,
		`CREATE TABLE page_settings (
			id bigserial PRIMARY KEY, slug varchar(255), content jsonb,
			created_at timestamptz DEFAULT now(), updated_at timestamptz DEFAULT now(), deleted_at timestamptz
		)`,
		`CREATE TABLE settings (
			id bigserial PRIMARY KEY, site_name text, site_email text, site_phone text, site_address text,
			site_description text, site_footer text, social_media_link jsonb,
			stripe_secret_key text, ssl_commerze_store_password text,
			created_at timestamptz DEFAULT now(), updated_at timestamptz DEFAULT now(), deleted_at timestamptz
		)`,
	}
	for _, stmt := range ddl {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create legacy test table: %v", err)
		}
	}

	seed := []string{
		`INSERT INTO events (title, description, location, starts_at, price, currency, status)
		 VALUES ('{"en":"Summer Fest","bn":"সামার ফেস্ট"}'::jsonb,
		         '{"en":"A live music festival in Dhaka.","bn":"ঢাকায় একটি লাইভ মিউজিক ফেস্টিভ্যাল।"}'::jsonb,
		         '{"en":"Dhaka","bn":"ঢাকা"}'::jsonb, '2026-12-20 18:00:00+06', 1500, 'BDT', 'approved')`,
		`INSERT INTO events (title, description, location, starts_at, price, currency, status)
		 VALUES ('{"en":"Draft Event"}'::jsonb, '{"en":"Not approved yet"}'::jsonb, '{"en":"Nowhere"}'::jsonb, now(), 100, 'BDT', 'pending')`,
		`INSERT INTO blogs (title, short_description, long_description, slug, status)
		 VALUES ('{"en":"Refund Guide"}'::jsonb, '{"en":"How refunds work"}'::jsonb,
		         '{"en":"Tickets can be refunded up to 48 hours before the event. Contact support with your booking code."}'::jsonb,
		         'refund-guide', 'approved')`,
		`INSERT INTO blogs (title, long_description, slug, status)
		 VALUES ('{"en":"Pending Draft"}'::jsonb, '{"en":"Should not be indexed"}'::jsonb, 'pending-draft', 'pending')`,
		`INSERT INTO faqs (question, answer, is_active, sort_order)
		 VALUES ('How do I request a refund?', 'You can request a refund from My bookings up to 48 hours before the event starts. Refunds are sent to the original payment method.', true, 1)`,
		`INSERT INTO faqs (question, answer, is_active, sort_order)
		 VALUES ('Inactive question?', 'Should not be indexed.', false, 2)`,
		`INSERT INTO page_settings (slug, content)
		 VALUES ('about', '{"hero":{"title":{"en":"About TicketBooking","bn":"টিকেটবুকিং সম্পর্কে"},"subtitle":{"en":"We help people discover live events.","bn":"আমরা মানুষকে লাইভ ইভেন্ট খুঁজে পেতে সাহায্য করি।"}}}'::jsonb)`,
		`INSERT INTO settings (site_name, site_email, site_description, social_media_link, stripe_secret_key, ssl_commerze_store_password)
		 VALUES ('TicketBooking', 'support@example.com', 'Book concerts and festivals.', '[{"Name":"Facebook","Link":"https://facebook.com/example"}]'::jsonb, 'sk_live_SHOULD_NOT_LEAK', 'ssl_SHOULD_NOT_LEAK')`,
	}
	for _, stmt := range seed {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("seed test data: %v", err)
		}
	}
	return db
}

func integrationConfig() config.RagConfig {
	return config.RagConfig{
		Enabled: true, VectorStore: VectorStoreJSONB,
		LLMProvider: "openrouter", LLMModel: "fake-chat",
		EmbeddingProvider: "openrouter", EmbeddingModel: "hash-embed", EmbeddingDimensions: 64,
		TopK: 5, MinScore: 0.15, ChunkSize: 300, ChunkOverlap: 50, RateLimitPerMin: 100,
	}
}

func TestIntegrationMigrateSyncAndSearchJSONB(t *testing.T) {
	db := integrationDB(t)
	ctx := context.Background()
	cfg := integrationConfig()
	if _, err := Migrate(db, cfg); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	repo := NewRepository(db, cfg)
	emb := hashEmbedder{dims: cfg.EmbeddingDimensions}
	chat := &fakeChat{answer: "You can request a refund from My bookings up to 48 hours before the event [1]."}
	svc := NewService(cfg, repo, emb, chat)

	sources, err := repo.CollectSources(ctx)
	if err != nil {
		t.Fatalf("CollectSources: %v", err)
	}
	// event en+bn (2), blog (1), faq (1), page en+bn (2), site (1) = 7
	if len(sources) != 7 {
		t.Fatalf("expected 7 collected sources, got %d: %+v", len(sources), sourceKeys(sources))
	}
	for _, src := range sources {
		if strings.Contains(src.Content, "SHOULD_NOT_LEAK") || strings.Contains(src.Content, "Draft Event") || strings.Contains(src.Content, "Inactive question") || strings.Contains(src.Content, "Pending Draft") {
			t.Fatalf("private or unpublished content leaked into source %s: %s", src.SourceKey, src.Content)
		}
	}
	if !hasSource(sources, "event:1:bn") || !hasSource(sources, "page:1:bn") {
		t.Fatalf("expected localized Bangla documents, got %v", sourceKeys(sources))
	}

	first, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if first.Created != 7 || first.Failed != 0 || first.DocumentsSeen != 7 {
		t.Fatalf("unexpected first sync: %+v", first)
	}
	second, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if second.Unchanged != 7 || second.Created != 0 || second.Updated != 0 {
		t.Fatalf("unexpected second sync: %+v", second)
	}

	docs, indexed, chunks, last, err := repo.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if docs != 7 || indexed != 7 || chunks == 0 || last == nil {
		t.Fatalf("unexpected stats docs=%d indexed=%d chunks=%d last=%v", docs, indexed, chunks, last)
	}

	queryVec, err := emb.Embed(ctx, []string{"How can I request a refund 48 hours before the event?"})
	if err != nil {
		t.Fatalf("embed query: %v", err)
	}
	results, err := repo.Search(ctx, queryVec[0], 5, 0.15)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected search results")
	}
	top := results[0]
	if top.SourceType != SourceTypeFAQ && top.SourceType != SourceTypeBlog {
		t.Fatalf("expected refund FAQ/blog as top result, got %s (%s): %s", top.SourceType, top.Title, top.Content)
	}
	if !strings.Contains(strings.ToLower(top.Content), "refund") {
		t.Fatalf("top result should mention refund: %s", top.Content)
	}

	res, err := svc.Chat(ctx, &dto.ChatRequest{Question: "How do I request a refund?", Language: "en"}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if !res.Grounded || len(res.Citations) == 0 || res.Answer == "" {
		t.Fatalf("unexpected chat response: %+v", res)
	}
	if !strings.Contains(strings.ToLower(res.Citations[0].Excerpt), "refund") {
		t.Fatalf("expected refund citation, got %+v", res.Citations[0])
	}

	// Reconcile: unapproving the event must remove its en+bn docs on next sync.
	if err := db.Exec(`UPDATE events SET status = 'canceled' WHERE id = 1`).Error; err != nil {
		t.Fatalf("update event: %v", err)
	}
	third, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("third Sync: %v", err)
	}
	if third.Removed != 2 || third.Unchanged != 5 {
		t.Fatalf("expected 2 removed and 5 unchanged, got %+v", third)
	}
	docs, _, _, _, _ = repo.Stats(ctx)
	if docs != 5 {
		t.Fatalf("expected 5 documents after reconciliation, got %d", docs)
	}
}

func TestIntegrationLiveProviders(t *testing.T) {
	if strings.TrimSpace(os.Getenv("RAG_TEST_LIVE")) != "1" {
		t.Skip("RAG_TEST_LIVE is not 1; skipping live provider integration test")
	}
	db := integrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	cfg := integrationConfig()
	cfg.LLMAPIKey = os.Getenv("RAG_TEST_LLM_API_KEY")
	cfg.LLMBaseURL = os.Getenv("RAG_TEST_LLM_BASE_URL")
	cfg.LLMModel = os.Getenv("RAG_TEST_LLM_MODEL")
	cfg.LLMMaxTokens = 1200
	cfg.LLMTimeout = 90 * time.Second
	cfg.EmbeddingAPIKey = os.Getenv("RAG_TEST_EMBEDDING_API_KEY")
	cfg.EmbeddingBaseURL = os.Getenv("RAG_TEST_EMBEDDING_BASE_URL")
	cfg.EmbeddingModel = os.Getenv("RAG_TEST_EMBEDDING_MODEL")
	cfg.EmbeddingDimensions = 1536
	cfg.VectorStore = VectorStoreJSONB
	if cfg.LLMAPIKey == "" || cfg.EmbeddingAPIKey == "" || cfg.LLMModel == "" || cfg.EmbeddingModel == "" {
		t.Skip("live provider test environment is incomplete")
	}

	if _, err := Migrate(db, cfg); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	chatModel, err := NewChatModel(cfg)
	if err != nil {
		t.Fatalf("NewChatModel: %v", err)
	}
	embedder, err := NewEmbedder(cfg)
	if err != nil {
		t.Fatalf("NewEmbedder: %v", err)
	}
	repo := NewRepository(db, cfg)
	svc := NewService(cfg, repo, embedder, chatModel)

	syncRes, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if syncRes.Created != 7 || syncRes.Failed != 0 {
		t.Fatalf("unexpected live sync result: %+v", syncRes)
	}

	res, err := svc.Chat(ctx, &dto.ChatRequest{Question: "How do I request a refund and how long before the event?", Language: "en"}, "127.0.0.1")
	if err != nil {
		t.Fatalf("live Chat: %v", err)
	}
	if strings.TrimSpace(res.Answer) == "" || len(res.Citations) == 0 {
		t.Fatalf("unexpected live chat response: %+v", res)
	}
	answerLower := strings.ToLower(res.Answer)
	if !strings.Contains(answerLower, "refund") || !strings.Contains(answerLower, "48") {
		t.Fatalf("live answer does not appear grounded in refund policy: %s", res.Answer)
	}
	t.Logf("live model=%s citations=%d answer=%s", res.Model, len(res.Citations), truncateRunes(res.Answer, 240))

	// Bangla answer check (content contains English + Bangla docs; model should answer in Bangla).
	bnRes, err := svc.Chat(ctx, &dto.ChatRequest{Question: "রিফান্ডের নিয়ম কী?", Language: "bn"}, "127.0.0.2")
	if err != nil {
		t.Fatalf("live Bangla Chat: %v", err)
	}
	if strings.TrimSpace(bnRes.Answer) == "" || len(bnRes.Citations) == 0 {
		t.Fatalf("unexpected live Bangla response: %+v", bnRes)
	}
	t.Logf("live Bangla citations=%d answer=%s", len(bnRes.Citations), truncateRunes(bnRes.Answer, 200))
}

func sourceKeys(sources []SourceDocument) []string {
	keys := make([]string, 0, len(sources))
	for _, s := range sources {
		keys = append(keys, fmt.Sprintf("%s (%s)", s.SourceKey, s.Language))
	}
	return keys
}

func hasSource(sources []SourceDocument, key string) bool {
	for _, s := range sources {
		if s.SourceKey == key {
			return true
		}
	}
	return false
}
