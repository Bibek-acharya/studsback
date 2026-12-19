package ai

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"studsphere/backend/internal/shared/config"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type fakeProvider struct {
	block bool
	reply string
	calls int
	// models records the model each request targeted, in order. It stays
	// empty for requests that ran on the provider's configured default.
	models []string
}

func (p *fakeProvider) StreamChat(ctx context.Context, msgs []Message, onToken func(string)) (string, error) {
	p.calls++
	if p.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	onToken(p.reply)
	return p.reply, nil
}

func (p *fakeProvider) StreamChatModel(ctx context.Context, model string, msgs []Message, onToken func(string)) (string, error) {
	p.models = append(p.models, model)
	return p.StreamChat(ctx, msgs, onToken)
}

// newFakeService builds a Service around a fake provider for Chat tests.
func newFakeService(p Provider) *Service {
	return &Service{
		provider:     p,
		sessions:     map[string][]Message{},
		sessionLocks: map[string]*sync.Mutex{},
		llmSlots:     make(chan struct{}, 1),
		httpClient:   &http.Client{},
		cache:        newAnswerCache(30*time.Minute, time.Now),
	}
}

// seededDB is an in-memory database holding one college row, so retrieval
// finds context and Chat reaches the provider.
func seededDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// In-memory SQLite gives every pooled connection its own database, and
	// retrieval queries tables concurrently; keep them all on one connection.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec(`CREATE TABLE colleges (id integer primary key, name text, description text, location text, deleted_at datetime)`).Error; err != nil {
		t.Fatalf("create colleges: %v", err)
	}
	if err := db.Exec(`INSERT INTO colleges (id, name, description, location) VALUES (12, 'KIST College', 'KIST offers BIT and BSc CSIT.', 'Kathmandu')`).Error; err != nil {
		t.Fatalf("seed colleges: %v", err)
	}
	return db
}

func TestChatRespectsRequestBudget(t *testing.T) {
	s := newFakeService(&fakeProvider{block: true})
	s.db = seededDB(t)
	cfg := &config.Config{LLMEnabled: true, LLMChatTimeout: 80 * time.Millisecond, AIRetrievalTimeout: 50 * time.Millisecond, LLMMaxConcurrent: 1}
	config.AppConfig = cfg
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	start := time.Now()
	err := s.Chat(context.Background(), &buf, ChatRequest{Message: "KIST College"})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Chat took %s, want under the 1s budget", elapsed)
	}
	if err == nil {
		t.Fatal("want the request budget to end the chat with an error")
	}
	// The handler owns the SSE error event (with the friendlier message), so
	// the service must not write one of its own.
	if strings.Contains(buf.String(), `"error"`) {
		t.Fatalf("service wrote an error event the handler will duplicate: %q", buf.String())
	}
}

func TestChatStreamsStatusThenTokens(t *testing.T) {
	// newFakeService is the constructor added with Task 1's fakeProvider.
	s := newFakeService(&fakeProvider{reply: `{"answer":"KIST offers BIT [College: KIST College]","sources":["College: KIST College"]}`})
	// The brief's snippet stops at the constructor: with no DB retrieval panics
	// and with no config the request has no timeouts, so seed both to reach the
	// provider.
	s.db = seededDB(t)
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	_ = s.Chat(context.Background(), &buf, ChatRequest{Message: "KIST"})
	out := buf.String()
	status := strings.Index(out, `"status"`)
	token := strings.Index(out, `"token"`)
	if status == -1 || token == -1 || status > token {
		t.Fatalf("want status before tokens, got %q", out)
	}
}

func TestChatReplacesStreamedTextWhenValidationRejectsIt(t *testing.T) {
	// The provider streams an answer carrying an invalid citation; validation
	// strips it, so the client needs a replace event to swap the bubble text.
	s := newFakeService(&fakeProvider{reply: `{"answer":"KIST offers BIT [College: KIST College] [College: MIT]","sources":["College: KIST College","College: MIT"]}`})
	s.db = seededDB(t)
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	_ = s.Chat(context.Background(), &buf, ChatRequest{Message: "KIST"})
	out := buf.String()
	if !strings.Contains(out, `"replace":"KIST offers BIT [College: KIST College]"`) {
		t.Fatalf("want a replace event with the validated answer, got %q", out)
	}
	replace := strings.Index(out, `"replace"`)
	done := strings.Index(out, `"done"`)
	if done == -1 || replace > done {
		t.Fatalf("want replace before done, got %q", out)
	}
}

func TestChatEmitsSourceLinks(t *testing.T) {
	// B14: a cited college must come back with the link to its page, so the
	// frontend can render a source chip under the answer.
	s := newFakeService(&fakeProvider{reply: `{"answer":"KIST offers BIT [College: KIST College]","sources":["College: KIST College"]}`})
	s.db = seededDB(t)
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	_ = s.Chat(context.Background(), &buf, ChatRequest{Message: "KIST"})
	out := buf.String()
	if !strings.Contains(out, `"url":"/find-college/12"`) {
		t.Fatalf("want the college page link in a sources event, got %q", out)
	}
	sources := strings.Index(out, `"sources"`)
	done := strings.Index(out, `"done"`)
	if sources == -1 || done == -1 || sources > done {
		t.Fatalf("want sources before done, got %q", out)
	}
}

func TestChatAnswersGeneralEducationQuestionWithoutContext(t *testing.T) {
	// BBA vs BBS matches no database row, so the answer must come from the
	// model's general knowledge with the official-notice line, not the
	// database fallback.
	p := &fakeProvider{reply: "BBA leans management; BBS is broader business study. Check the official notice or the college's page for exact dates and fees."}
	s := newFakeService(p)
	s.db = seededDB(t)
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	_ = s.Chat(context.Background(), &buf, ChatRequest{Message: "What is the difference between BBA and BBS?"})
	out := buf.String()
	if p.calls == 0 {
		t.Fatalf("general education question should reach the provider, got %q", out)
	}
	if !strings.Contains(out, "Check the official notice") {
		t.Fatalf("want the official-notice line in the answer, got %q", out)
	}
	if strings.Contains(out, "don't see that in our database") || strings.Contains(out, "couldn't find") {
		t.Fatalf("general question must not get a database fallback, got %q", out)
	}
}

func TestDeterministicAnswer(t *testing.T) {
	// The greeting names the assistant, so it must use the one brand name.
	answer, ok := deterministicAnswer("hi")
	if !ok {
		t.Fatal(`"hi" should get a deterministic greeting`)
	}
	if !strings.Contains(answer, "Sphere AI by Studsphere") {
		t.Fatalf("greeting should contain the brand name, got %q", answer)
	}
}

func TestAnswerCacheTTLZeroDisables(t *testing.T) {
	prev := config.AppConfig
	config.AppConfig = &config.Config{AICacheTTLMinutes: 0}
	t.Cleanup(func() { config.AppConfig = prev })

	ttl := answerCacheTTL()
	if ttl != 0 {
		t.Fatalf("answerCacheTTL() = %s, want 0 (disabled)", ttl)
	}
	cache := newAnswerCache(ttl, time.Now)
	cache.Set("key", "value")
	if _, ok := cache.Get("key"); ok {
		t.Fatal("a zero TTL must disable the cache")
	}
}

func TestChatGivesScopeReplyForOffTopicQuestion(t *testing.T) {
	// Off-topic questions get a fixed reply explaining what SphereAI covers,
	// without spending an LLM call.
	p := &fakeProvider{reply: "never used"}
	s := newFakeService(p)
	s.db = seededDB(t)
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	_ = s.Chat(context.Background(), &buf, ChatRequest{Message: "Who won the last football world cup?"})
	out := buf.String()
	if p.calls != 0 {
		t.Fatalf("off-topic question must not call the provider, calls = %d", p.calls)
	}
	if !strings.Contains(out, "I help with colleges, courses, exams and scholarships in Nepal.") {
		t.Fatalf("want the scope reply, got %q", out)
	}
}

// The extraction call is routing work, so it must run on the small router
// model, not the answer model.
func TestPlanQueryUsesRouterModel(t *testing.T) {
	prev := config.AppConfig
	config.AppConfig = &config.Config{LLMModel: "answer-model", LLMRouterModel: "router-model"}
	t.Cleanup(func() { config.AppConfig = prev })

	p := &fakeProvider{reply: `{"terms":["kist","fees"]}`}
	s := newFakeService(p)
	s.planQuery(context.Background(), "fees there?", nil)

	if len(p.models) != 1 || p.models[0] != "router-model" {
		t.Fatalf("models = %v, want one request on router-model", p.models)
	}
}

func TestSystemPromptIsSlim(t *testing.T) {
	s := &Service{}
	contextStr := s.buildContext([]contextResult{
		{Type: "college", Title: "KIST College", URL: "/find-college/12", Content: "KIST offers BIT and BSc CSIT."},
		{Type: "course", Title: "BSc CSIT", Content: "A four-year computer science course."},
		{Type: "scholarship", Title: "Merit Scholarship", Content: "Tuition support for top students."},
	})
	prompt := s.buildSystemPrompt(contextStr)

	// Every numbered rule survives the slimming.
	for n := 1; n <= 13; n++ {
		if !strings.Contains(prompt, fmt.Sprintf("\n%d. ", n)) {
			t.Errorf("system prompt is missing rule %d", n)
		}
	}
	// One worked example is enough; rule 9 already gives the JSON format.
	if got := strings.Count(prompt, "- Student:"); got != 1 {
		t.Errorf("system prompt has %d examples, want 1", got)
	}
	if len(prompt) >= 2500 {
		t.Errorf("system prompt is %d characters for three context items, want under 2,500", len(prompt))
	}
}

func TestCapContextItemsDedupesAndCaps(t *testing.T) {
	items := []contextResult{
		{Type: "college", Title: "KIST College"},
		{Type: "college", Title: "KIST College"},
		{Type: "course", Title: "BSc CSIT"},
		{Type: "scholarship", Title: "Merit Scholarship"},
	}
	got := capContextItems(items, 2)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Title != "KIST College" || got[1].Title != "BSc CSIT" {
		t.Fatalf("got %#v", got)
	}
}

func TestValidateResponse(t *testing.T) {
	s := &Service{}
	ctx := []contextResult{{Type: "college", Title: "Kathmandu University"}}

	t.Run("valid json keeps cited answer", func(t *testing.T) {
		raw := `{"answer": "KU offers BE [College: Kathmandu University].", "sources": ["College: Kathmandu University"]}`
		got, _, ok := s.validateResponse(raw, ctx)
		if !strings.Contains(got, "KU offers BE") {
			t.Fatalf("got %q", got)
		}
		if !ok {
			t.Fatal("a parsed answer with a valid citation must report as validated")
		}
	})

	t.Run("cited source returns its page link", func(t *testing.T) {
		ctx := []contextResult{{Type: "college", Title: "KIST College", URL: "/find-college/12"}}
		raw := `{"answer": "KIST offers BIT [College: KIST College].", "sources": ["College: KIST College"]}`
		_, sources, _ := s.validateResponse(raw, ctx)
		if len(sources) != 1 || sources[0] != (sourceLink{Label: "College: KIST College", URL: "/find-college/12", Type: "college"}) {
			t.Fatalf("got %#v", sources)
		}
	})

	t.Run("fenced json is extracted", func(t *testing.T) {
		raw := "```json\n{\"answer\": \"KU exists [College: Kathmandu University].\", \"sources\": [\"College: Kathmandu University\"]}\n```"
		got, _, _ := s.validateResponse(raw, ctx)
		if !strings.Contains(got, "KU exists") {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("plain text reply is shown, not database fallback", func(t *testing.T) {
		raw := "The best colleges in Nepal include Kathmandu University [College: Kathmandu University]."
		got, _, ok := s.validateResponse(raw, ctx)
		if strings.Contains(got, "don't see that") {
			t.Fatalf("parse failure must not return the database fallback, got %q", got)
		}
		if got != raw {
			t.Fatalf("raw reply should be returned verbatim, got %q", got)
		}
		if ok {
			t.Fatal("a parse-failure reply must not report as validated")
		}
	})

	t.Run("paraphrased citation with whitespace mismatch is kept", func(t *testing.T) {
		raw := `{"answer": "Programs include BEc-LL.B [Course: Bachelor of Economics & Bachelor of Law(BEc-LL.B)].", "sources": ["Course: Bachelor of Economics & Bachelor of Law(BEc-LL.B)"]}`
		ctx := []contextResult{{Type: "course", Title: "Bachelor of Economics & Bachelor of Law (BEc-LL.B)"}}
		got, _, _ := s.validateResponse(raw, ctx)
		if !strings.Contains(got, "Programs include") || strings.Contains(got, "don't see that") {
			t.Fatalf("whitespace-differing citation must validate, got %q", got)
		}
	})

	t.Run("unrelated citation is stripped and answer falls back", func(t *testing.T) {
		raw := `{"answer": "MIT is great [College: MIT].", "sources": ["College: MIT"]}`
		got, _, _ := s.validateResponse(raw, ctx)
		if !strings.Contains(got, "don't see that") {
			t.Fatalf("unrelated source must trigger fallback, got %q", got)
		}
	})

	t.Run("empty reply falls back", func(t *testing.T) {
		got, _, _ := s.validateResponse("", ctx)
		if !strings.Contains(got, "don't see that") {
			t.Fatalf("got %q", got)
		}
	})
}

// A stalled embedding service must not eat the retrieval budget: keyword search
// still runs, and still finds the college, once the embedding gives up.
func TestRetrievalFallsBackToKeywordWhenEmbeddingStalls(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	s.db = seededDB(t)
	config.AppConfig = &config.Config{EmbeddingEnabled: true}
	defer func() { config.AppConfig = nil }()

	oldFn, oldTimeout := generateEmbedding, embeddingTimeout
	generateEmbedding = func(ctx context.Context, _ string) ([]float32, error) {
		<-ctx.Done() // the embedding server never answers
		return nil, ctx.Err()
	}
	embeddingTimeout = 50 * time.Millisecond
	defer func() { generateEmbedding, embeddingTimeout = oldFn, oldTimeout }()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	items := s.retrieveContext(ctx, queryPlan{Terms: []string{"KIST"}})
	if len(items) == 0 || items[0].Title != "KIST College" {
		t.Fatalf("items = %+v, want the KIST College keyword match", items)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("retrieval took %s; the stalled embedding was not cut off", elapsed)
	}
}

func TestChatSaysSoWhenTheSearchTimesOut(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	s.db = seededDB(t)
	config.AppConfig = &config.Config{LLMEnabled: true, EmbeddingEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 50 * time.Millisecond, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()
	oldFn, oldTimeout := generateEmbedding, embeddingTimeout
	generateEmbedding = func(ctx context.Context, _ string) ([]float32, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	embeddingTimeout = time.Minute // longer than the retrieval budget: the whole search runs out
	defer func() { generateEmbedding, embeddingTimeout = oldFn, oldTimeout }()

	var buf bytes.Buffer
	if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "tell me about KIST College"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "taking too long") || strings.Contains(buf.String(), "couldn't find") {
		t.Fatalf("reply = %q, want the timeout message", buf.String())
	}
}

// Colleges live in institution_users in production (the colleges table is
// empty), so keyword search must read it and link to /find-college/<id>.
func TestKeywordSearchFindsInstitutionColleges(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	s.db = seededDB(t)
	if err := s.db.Exec(`CREATE TABLE institution_users (id integer primary key, institution_name text, about text, deleted_at datetime)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec(`INSERT INTO institution_users (id, institution_name, about, deleted_at) VALUES
		(42, 'KIST Institute', 'Offers BIT.', NULL),
		(43, 'KIST Old Campus', 'Closed.', '2026-01-01')`).Error; err != nil {
		t.Fatal(err)
	}
	var found []contextResult
	for _, it := range s.keywordSearch(context.Background(), []string{"kist"}) {
		if it.Type == "college" && it.URL == "/find-college/42" {
			found = append(found, it)
		}
		if it.Title == "KIST Old Campus" {
			t.Errorf("a deleted institution was returned: %+v", it)
		}
	}
	if len(found) != 1 || found[0].Title != "KIST Institute" {
		t.Fatalf("institution results = %+v, want KIST Institute at /find-college/42", found)
	}
}

// A model "not in database" reply to a question that is not about education
// is a scope reply, not a suggestion to rephrase.
func TestOffTopicQuestionGetsScopeReplyEvenWhenSomethingMatched(t *testing.T) {
	s := newFakeService(&fakeProvider{reply: `{"answer":"I don't see that in our database.","sources":[]}`})
	s.db = seededDB(t)
	config.AppConfig = &config.Config{LLMEnabled: true, LLMChatTimeout: 5 * time.Second, AIRetrievalTimeout: 2 * time.Second, LLMMaxConcurrent: 1}
	defer func() { config.AppConfig = nil }()

	var buf bytes.Buffer
	if err := s.Chat(context.Background(), &buf, ChatRequest{Message: "who won the kist football match"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), offTopicReply) {
		t.Fatalf("stream = %q, want the scope reply", buf.String())
	}
}

func seedCourses(t *testing.T, s *Service) {
	t.Helper()
	if err := s.db.Exec(`CREATE TABLE courses (id integer primary key, title text, description text, field text,
		level text, duration text, est_fee text, affiliation text, affiliation_id integer, eligibility_text text, career_path text, status text DEFAULT 'published', deleted_at datetime)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec(`CREATE TABLE universities (id integer primary key, name text)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec(`INSERT INTO courses (id, title, description, field, level, duration, est_fee, affiliation, eligibility_text, career_path, deleted_at) VALUES
		(122, 'BBA', '', '', '', '', '', '', '', '', '2026-09-01'),
		(5, 'MBA in Finance', 'A BBA graduate can continue here for money matters.', 'Management', 'Master', '2 years', '', '', '', '', NULL),
		(10, 'Bachelor of Business Administration (BBA)', 'Four-year management degree.', 'Management', 'Bachelor', '4 years', 'NPR 6,00,000', 'Tribhuvan University', 'Pass +2 with 45%', 'Manager, analyst', NULL)`).Error; err != nil {
		t.Fatal(err)
	}
}

// A soft-deleted course must never reach the model, and among live matches the
// course whose title matches comes first and carries its facts.
func TestKeywordSearchSkipsDeletedAndRanksTitleMatchesWithFacts(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	s.db = seededDB(t)
	seedCourses(t, s)

	var courses []contextResult
	for _, it := range s.keywordSearch(context.Background(), []string{"bba"}) {
		if it.Type == "course" {
			courses = append(courses, it)
		}
	}
	if len(courses) != 2 {
		t.Fatalf("courses = %+v, want the two live matches only", courses)
	}
	for _, c := range courses {
		if c.ID == 122 {
			t.Fatalf("soft-deleted course 122 was returned")
		}
	}
	if courses[0].ID != 10 {
		t.Errorf("first = %d, want 10 (title match) before 5 (description mention)", courses[0].ID)
	}
	for _, want := range []string{"4 years", "NPR 6,00,000", "Tribhuvan University", "Pass +2 with 45%", "Manager, analyst", "Four-year management degree."} {
		if !strings.Contains(courses[0].Content, want) {
			t.Errorf("content %q is missing %q", courses[0].Content, want)
		}
	}
}

func TestBuildContextStripsHTMLFromContent(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	out := s.buildContext([]contextResult{{
		Type: "course", Title: "BBA", URL: "/course-finder/10",
		Content: `Eligibility: <p><strong style="color: red">Applicants&nbsp;must</strong></p><ul><li>Pass +2 &amp; 45%</li></ul>`,
	}})
	if strings.ContainsAny(out, "<>") || strings.Contains(out, "&nbsp;") || strings.Contains(out, "&amp;") {
		t.Fatalf("context still has markup: %q", out)
	}
	if !strings.Contains(out, "Applicants must Pass +2 & 45%") {
		t.Fatalf("context = %q, want readable text with single spaces", out)
	}
}

// Several courses can share a title (BBS has five live rows). The draft one is
// hidden, and of the published ones the richest comes first, so the answer links
// the course page that actually has content.
func TestKeywordSearchPrefersPublishedAndRichestAmongSameTitle(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	s.db = seededDB(t)
	seedCourses(t, s)
	if err := s.db.Exec(`INSERT INTO courses (id, title, description, status) VALUES
		(3, 'Bachelor of Business Studies (BBS)', 'Draft copy, long long long long long long long long long long long long text.', 'draft'),
		(22, 'Bachelor of Business Studies (BBS)', 'Short.', 'published'),
		(191, 'Bachelor of Business Studies (BBS)', 'The fullest description of the BBS degree with admission details.', 'published')`).Error; err != nil {
		t.Fatal(err)
	}
	var ids []uint
	for _, it := range s.keywordSearch(context.Background(), []string{"bbs"}) {
		if it.Type == "course" {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) != 2 || ids[0] != 191 || ids[1] != 22 {
		t.Fatalf("course ids = %v, want [191 22] (draft 3 hidden, richest first)", ids)
	}
}

// The same degree is a separate course per university (affiliation_id points at
// universities). Each must reach the model under its own name, with its
// university, so "tell me about BBS" can compare them instead of keeping one.
func TestKeywordSearchKeepsSameDegreeAtDifferentUniversities(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	s.db = seededDB(t)
	seedCourses(t, s)
	if err := s.db.Exec(`INSERT INTO universities (id, name) VALUES (51, 'Tribhuvan University'), (48, 'Purbanchal University');
		INSERT INTO courses (id, title, description, affiliation_id, status) VALUES
		(22, 'Bachelor of Business Studies (BBS)', 'TU version.', 51, 'published'),
		(533, 'Bachelor of Business Studies (BBS)', 'PU version.', 48, 'published')`).Error; err != nil {
		t.Fatal(err)
	}
	items := capContextItems(s.keywordSearch(context.Background(), []string{"bbs"}), 8)
	got := map[uint]contextResult{}
	for _, it := range items {
		got[it.ID] = it
	}
	for id, uni := range map[uint]string{22: "Tribhuvan University", 533: "Purbanchal University"} {
		it, ok := got[id]
		if !ok {
			t.Fatalf("course %d dropped; items = %+v", id, items)
		}
		if !strings.Contains(it.Title, uni) || !strings.Contains(it.Content, "Affiliation: "+uni) {
			t.Errorf("course %d = %+v, want the university %q in title and content", id, it, uni)
		}
	}
}

// "kist college": 44 institutions have "college" in the name, but only the one
// matching both words is what was asked for. It must rank first, not be lost
// behind whichever "college" rows have the longest description.
func TestKeywordSearchRanksRowsMatchingMoreTermsFirst(t *testing.T) {
	s := newFakeService(&fakeProvider{})
	s.db = seededDB(t)
	if err := s.db.Exec(`CREATE TABLE institution_users (id integer primary key, institution_name text, about text, deleted_at datetime)`).Error; err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 9; i++ {
		if err := s.db.Exec(`INSERT INTO institution_users (id, institution_name, about) VALUES (?, ?, ?)`,
			i, fmt.Sprintf("Other College %d", i), strings.Repeat("long description ", 50)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.Exec(`INSERT INTO institution_users (id, institution_name, about) VALUES (42, 'KIST College &SS', 'Short.')`).Error; err != nil {
		t.Fatal(err)
	}
	var first *contextResult
	for _, it := range s.keywordSearch(context.Background(), []string{"kist", "college"}) {
		if it.Type == "college" {
			it := it
			first = &it
			break
		}
	}
	if first == nil || first.ID != 42 {
		t.Fatalf("first college = %+v, want KIST College (id 42)", first)
	}
}
