package ai

import (
	"context"
	"log"
	"strings"

	"studsphere/backend/internal/shared/config"
)

// lang is the language a student wrote in, so Chat can reply in it and
// translate to English only for retrieval.
type lang int

const (
	langEnglish lang = iota
	langNepali
	langRomanizedNepali
)

// romanizedNepaliKeywords are common Nepali words written in Latin script.
// English shares some of them ("ma", "ho"), so one hit proves nothing; two or
// more mark the message as Romanized Nepali.
var romanizedNepaliKeywords = map[string]struct{}{
	"kati": {}, "kina": {}, "kun": {}, "ramro": {}, "padhna": {}, "paisa": {},
	"lagcha": {}, "cha": {}, "ho": {}, "ma": {}, "teta": {}, "tyo": {},
}

// detectLanguage labels s by script first (Devanagari is unambiguous), then by
// how many Romanized Nepali keywords it carries.
func detectLanguage(s string) lang {
	if containsDevanagari(s) {
		return langNepali
	}
	hits := 0
	seen := make(map[string]struct{})
	for _, field := range strings.Fields(strings.ToLower(s)) {
		token := stripPunctuation(field)
		if _, ok := romanizedNepaliKeywords[token]; !ok {
			continue
		}
		if _, dup := seen[token]; dup {
			continue
		}
		seen[token] = struct{}{}
		hits++
	}
	if hits >= 2 {
		return langRomanizedNepali
	}
	return langEnglish
}

// translationPrompt asks for an English rendering of the student's message so
// retrieval searches English terms; the reply prompt keeps the original.
const translationPrompt = `You translate a student's message into English for searching a Nepali college, course, exam and scholarship database.
The message may be Nepali (Devanagari) or Romanized Nepali.
Reply with the English translation only: no quotes, no explanation, no notes.
Keep college names, course names, and numbers exactly as written.`

// translateForRetrieval returns an English version of message to search with.
// English passes through untouched, and any failure returns the original
// message so translation can never fail a chat.
func (s *Service) translateForRetrieval(ctx context.Context, message string, l lang) string {
	if l == langEnglish || s.provider == nil {
		return message
	}
	// Translation is routing work, so it runs on the small router model
	// (LLM_ROUTER_MODEL, defaulting to the answer model).
	if config.AppConfig.RouterModel() == "" {
		return message
	}
	if err := s.acquireLLMSlot(ctx); err != nil {
		return message
	}
	defer s.releaseLLMSlot()

	messages := []Message{
		{Role: "system", Content: translationPrompt},
		{Role: "user", Content: message},
	}
	reply, err := streamOnModel(ctx, s.provider, config.AppConfig.RouterModel(), messages, func(string) {})
	if err != nil {
		log.Printf("ai: translation failed, retrieving with the original message: %v", err)
		return message
	}
	if translated := strings.TrimSpace(reply); translated != "" {
		return translated
	}
	return message
}
