package search

import (
	"context"
	"errors"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"studsphere/backend/internal/search/queryparser"
	"studsphere/backend/internal/search/ranking"
	"studsphere/backend/internal/search/retrieval"
	"studsphere/backend/internal/shared/config"

	"gorm.io/gorm"
)

type SearchService struct {
	meiliRetriever   candidateRetriever
	vecRetriever     candidateRetriever
	rrf              *ranking.RRFScorer
	exactMatcher     *ranking.ExactMatcher
	businessBoost    *ranking.BusinessBooster
	db               *gorm.DB
	embeddingEnabled bool
}

// candidateRetriever is the retrieval capability search needs from a backend.
// Kept narrow so tests can fake a retriever without a live index or database.
type candidateRetriever interface {
	Search(ctx context.Context, req retrieval.SearchRequest) ([]retrieval.Candidate, error)
}

// facetRetriever is the optional capability to aggregate facet counts; only the
// keyword backend implements it today.
type facetRetriever interface {
	GetFacets(ctx context.Context, req retrieval.SearchRequest, facetAttributes []string) map[string]map[string]int
}

type HybridSearchRequest struct {
	Query         string
	Category      string
	Location      string
	Type          string
	RatingMin     float64
	University    string
	Sort          string
	Intent        string
	Page          int
	Limit         int
	IncludeFacets bool
}

func NewSearchService(
	db *gorm.DB,
	meiliRetriever *retrieval.MeilisearchRetriever,
	vecRetriever *retrieval.VectorRetriever,
	embeddingEnabled bool,
) *SearchService {
	return &SearchService{
		db:               db,
		meiliRetriever:   meiliRetriever,
		vecRetriever:     vecRetriever,
		embeddingEnabled: embeddingEnabled,
		rrf:              ranking.NewRRFScorer(60),
		exactMatcher: ranking.NewExactMatcher(ranking.ExactMatchConfig{
			TitleExact:  0.5,
			TitlePhrase: 0.2,
			TitlePrefix: 0.1,
			TokenMatch:  0.05,
			DescMatch:   0.005,
		}),
		businessBoost: ranking.NewBusinessBooster(ranking.BusinessBoostConfig{
			News:  ranking.EntityBoost{FreshnessBoost: 0.03},
			Event: ranking.EntityBoost{FreshnessBoost: 0.05},
			Blog:  ranking.EntityBoost{FreshnessBoost: 0.01},
		}),
	}
}

func (s *SearchService) IsEmbeddingEnabled() bool {
	return s.embeddingEnabled
}

func (s *SearchService) Search(ctx context.Context, req HybridSearchRequest) *SearchResponse {
	start := time.Now()

	if req.Page < 1 {
		req.Page = 1
	}
	if req.Page > 5 {
		req.Page = 5
	}
	if req.Limit < 1 {
		req.Limit = 20
	}
	if req.Limit > 50 {
		req.Limit = 50
	}

	cat := resolveCategoryKey(req.Query, req.Category)

	retrievalReq := retrieval.SearchRequest{
		Query: req.Query,
		Filters: retrieval.SearchFilters{
			Category:   cat,
			Location:   req.Location,
			Type:       req.Type,
			RatingMin:  req.RatingMin,
			University: req.University,
		},
		Limit: 100,
	}

	meiliCh := make(chan []retrieval.Candidate, 1)
	vecCh := make(chan []retrieval.Candidate, 1)
	facetsCh := make(chan map[string]map[string]int, 1)
	meiliErrCh := make(chan error, 1)
	vecErrCh := make(chan error, 1)

	// ponytail: bound keyword retrieval too. Without this a hung Meilisearch
	// blocks the whole request: the vector and facet caps below are never
	// reached because they run after this receive.
	mctx, mcancel := context.WithTimeout(ctx, config.AppConfig.SearchMeiliTimeout)
	defer mcancel()

	go func() {
		candidates, err := s.meiliRetriever.Search(mctx, retrievalReq)
		if err != nil {
			log.Printf("search: meilisearch error: %v", err)
			meiliErrCh <- err
			meiliCh <- nil
			return
		}
		meiliErrCh <- nil
		meiliCh <- candidates
	}()

	if s.embeddingEnabled && req.Query != "" {
		go func() {
			candidates, err := s.vecRetriever.Search(ctx, retrievalReq)
			if err != nil {
				log.Printf("search: vector error: %v", err)
				vecErrCh <- err
				vecCh <- nil
				return
			}
			vecErrCh <- nil
			vecCh <- candidates
		}()
	} else {
		vecErrCh <- nil
		vecCh <- nil
	}

	// ponytail: nothing reads facets (search page ignores them) — only fetch when asked via ?facets=1
	if req.IncludeFacets {
		go func() {
			facets := map[string]map[string]int{}
			if fr, ok := s.meiliRetriever.(facetRetriever); ok {
				facets = fr.GetFacets(ctx, retrievalReq, []string{"location", "college_type", "rating"})
			}
			facetsCh <- facets
		}()
	}

	// The retriever gets mctx, but the select is what guarantees the bound:
	// a backend that ignores its context still cannot hold the request.
	var meiliResults []retrieval.Candidate
	var meiliErr error
	meiliStart := time.Now()
	select {
	case meiliResults = <-meiliCh:
		meiliErr = <-meiliErrCh
	case <-mctx.Done():
		meiliErr = mctx.Err()
		log.Printf("search: meilisearch gave up after %s", time.Since(meiliStart))
	}
	meiliDur := time.Since(meiliStart)

	// ponytail: cold embedding APIs take ~60s; never let vector/facets block keyword results
	var vecResults []retrieval.Candidate
	var vecErr error
	vecStart := time.Now()
	select {
	case vecResults = <-vecCh:
		vecErr = <-vecErrCh
	case <-time.After(3 * time.Second):
		vecErr = errors.New("vector search timed out")
	}
	vecDur := time.Since(vecStart)

	logSearch := func(quality string, results int) {
		log.Printf("search: q=%q cat=%s intent=%s location=%s results=%d meili_ms=%d vec_ms=%d total_ms=%d quality=%s",
			req.Query, cat, req.Intent, req.Location, results,
			meiliDur.Milliseconds(), vecDur.Milliseconds(), time.Since(start).Milliseconds(), quality)
	}

	var facets map[string]map[string]int
	if req.IncludeFacets {
		select {
		case facets = <-facetsCh:
		case <-time.After(2 * time.Second):
			facets = map[string]map[string]int{}
		}
	}

	// Track retrieval quality
	var retrievalErrors []string
	quality := "full"

	if meiliErr != nil {
		retrievalErrors = append(retrievalErrors, "Keyword search unavailable")
	}
	if vecErr != nil && s.embeddingEnabled {
		retrievalErrors = append(retrievalErrors, "Vector search unavailable")
	}

	// If keyword search failed and there's nothing from vector, report error.
	// (Meilisearch success with zero hits is a genuine empty, not an error.)
	if meiliErr != nil && vecResults == nil {
		logSearch("error", 0)
		return &SearchResponse{
			Items:           []SearchItem{},
			Category:        nil,
			CategoryKey:     "",
			Meta:            PaginationMeta{Page: req.Page, Limit: req.Limit, Total: 0, Pages: 0},
			Facets:          facets,
			RetrievalErrors: retrievalErrors,
			IsVectorEnabled: s.embeddingEnabled,
			Quality:         "error",
		}
	}

	// Set quality based on what's available
	if len(retrievalErrors) > 0 {
		if meiliResults == nil && vecResults != nil {
			quality = "vector-only"
		} else if meiliResults != nil && vecResults == nil {
			quality = "keyword-only"
		} else {
			quality = "degraded"
		}
	}

	merged := mergeCandidates(meiliResults, vecResults)
	sourceRanks := buildSourceRanks(meiliResults, vecResults)
	merged = filterRelevantCandidates(merged, req.Query)
	ranked := s.rrf.RankCandidates(merged, sourceRanks)
	ranked = s.exactMatcher.Boost(ranked, req.Query)

	// Apply intent-aware boost
	if req.Intent != "" {
		intentBoost := queryparser.IntentBoost(req.Intent, cat)
		if intentBoost > 0 {
			for i := range ranked {
				ranked[i].Score += intentBoost
			}
		}
	}

	if req.Sort != "" && req.Sort != "relevance" {
		applySort(ranked, req.Sort)
	} else if req.Intent == "top" {
		applySort(ranked, "rating_desc")
	}
	ranked = deduplicateCandidates(ranked)

	total := len(ranked)
	startIdx := (req.Page - 1) * req.Limit
	endIdx := startIdx + req.Limit
	if startIdx > total {
		startIdx = total
	}
	if endIdx > total {
		endIdx = total
	}
	paged := ranked[startIdx:endIdx]

	items := make([]SearchItem, len(paged))
	for i, c := range paged {
		items[i] = SearchItem{
			ID:                       c.ID,
			Type:                     string(c.Type),
			Title:                    c.Title,
			Description:              c.Description,
			Image:                    c.Image,
			Banner:                   c.Banner,
			Logo:                     c.Logo,
			Slug:                     c.Slug,
			Rating:                   c.Rating,
			Reviews:                  c.Reviews,
			Programs:                 c.Programs,
			Colleges:                 c.Colleges,
			Rank:                     c.EntityRank,
			Location:                 c.Location,
			InstitutionType:          c.EntityType,
			University:               c.University,
			NonUniversityAffiliation: c.NonUniversityAffiliation,
			Duration:                 c.Duration,
			Field:                    c.Field,
			EstimatedFee:             c.EstimatedFee,
			Website:                  c.Website,
			Featured:                 c.Featured,
			Verified:                 c.Verified,
			Claimed:                  c.Claimed,
			Popular:                  c.Popular,
		}
	}

	var catPtr *SearchCategory
	if cat != "" {
		if meta, ok := categoryMeta[categoryMetaKey(cat)]; ok {
			m := meta
			m.Key = cat
			catPtr = &m
		}
	}

	pages := int(math.Ceil(float64(total) / float64(req.Limit)))

	logSearch(quality, total)

	return &SearchResponse{
		Items:       items,
		Category:    catPtr,
		CategoryKey: cat,
		Meta: PaginationMeta{
			Page:  req.Page,
			Limit: req.Limit,
			Total: int64(total),
			Pages: pages,
		},
		Facets:          facets,
		RetrievalErrors: retrievalErrors,
		IsVectorEnabled: s.embeddingEnabled,
		Quality:         quality,
	}
}

func candidateKey(c retrieval.Candidate) string {
	return string(c.Type) + ":" + strconv.FormatUint(uint64(c.ID), 10)
}

func mergeCandidates(meili, vec []retrieval.Candidate) []retrieval.Candidate {
	positions := make(map[string]int)
	var result []retrieval.Candidate

	for _, c := range meili {
		key := candidateKey(c)
		if _, exists := positions[key]; !exists {
			positions[key] = len(result)
			result = append(result, c)
		}
	}
	for _, c := range vec {
		key := candidateKey(c)
		if idx, exists := positions[key]; exists {
			result[idx].VectorScore = c.VectorScore
		} else {
			positions[key] = len(result)
			result = append(result, c)
		}
	}

	return result
}

func filterRelevantCandidates(candidates []retrieval.Candidate, query string) []retrieval.Candidate {
	if query == "" {
		return candidates
	}

	filtered := make([]retrieval.Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.LexicalScore >= 0.2 || candidate.VectorScore >= 0.55 {
			filtered = append(filtered, candidate)
		}
	}
	return filtered
}

func deduplicateCandidates(candidates []retrieval.Candidate) []retrieval.Candidate {
	seen := make(map[string]bool)
	result := make([]retrieval.Candidate, 0, len(candidates))

	for _, candidate := range candidates {
		if candidate.Type != retrieval.EntityCollege && candidate.Type != retrieval.EntityInstitution {
			result = append(result, candidate)
			continue
		}

		title := strings.Join(strings.Fields(strings.ToLower(candidate.Title)), " ")
		location := strings.Join(strings.Fields(strings.ToLower(candidate.Location)), " ")
		if title == "" || location == "" {
			result = append(result, candidate)
			continue
		}

		key := title + "|" + location
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, candidate)
	}

	return result
}

func buildSourceRanks(meili, vec []retrieval.Candidate) map[string][]int {
	ranks := make(map[string][]int)
	for _, c := range meili {
		key := candidateKey(c)
		ranks[key] = append(ranks[key], c.Rank)
	}
	for _, c := range vec {
		key := candidateKey(c)
		ranks[key] = append(ranks[key], c.Rank)
	}
	return ranks
}

func applySort(candidates []retrieval.Candidate, sortBy string) {
	switch sortBy {
	case "relevance":
		// Already sorted by score (default from RRF ranking)
	case "rating_desc":
		sort.Slice(candidates, func(i, j int) bool {
			// Sort by rating descending, then by score as tiebreaker
			if candidates[i].Rating != candidates[j].Rating {
				return candidates[i].Rating > candidates[j].Rating
			}
			return candidates[i].Score > candidates[j].Score
		})
	case "created_at_desc":
		// Note: Requires CreatedAt field in Candidate struct
		// For now, sort by Rank (Meilisearch insertion order approximation)
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].Rank < candidates[j].Rank
		})
	case "title_asc":
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].Title < candidates[j].Title
		})
	default:
		// Default to relevance
	}
}
