package mocktests

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// CSV question import.
//
// The server parses and validates; it does NOT save. The admin editor merges the
// returned questions into its draft and saves through the normal create/update,
// so an import is previewable and nothing half-imported can reach the database.
//
// Format, one question per row, header row required (case-insensitive):
//
//	question, option_a, option_b, option_c, option_d, answer [, topic] [, explanation]
//
// option_c and option_d may be blank (a two- or three-option question). `answer`
// is the letter of the correct option. Marks are not a column: grading awards one
// mark per correct answer.

const (
	// MaxImportBytes bounds the upload; 500 questions of generous length fit well under it.
	MaxImportBytes = 2 << 20
	// MaxImportRows matches the per-test question cap.
	MaxImportRows = maxQuestionsPerTest
	// maxReportedRowErrors keeps a hopeless file from producing a huge response.
	maxReportedRowErrors = 50
)

// ImportRowError is one problem, pointing at the spreadsheet row (header = row 1).
type ImportRowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// ImportResult is what the preview endpoint returns.
type ImportResult struct {
	Questions []QuestionInput  `json:"questions"`
	Errors    []ImportRowError `json:"errors"`
	// Skipped counts rows left out because of errors.
	Skipped int `json:"skipped"`
}

var ErrImportEmpty = errors.New("the file has no question rows")

var headerAliases = map[string]string{
	"question": "question", "question_text": "question", "questions": "question", "q": "question",
	"option_a": "a", "a": "a", "option a": "a", "optiona": "a",
	"option_b": "b", "b": "b", "option b": "b", "optionb": "b",
	"option_c": "c", "c": "c", "option c": "c", "optionc": "c",
	"option_d": "d", "d": "d", "option d": "d", "optiond": "d",
	"answer": "answer", "correct": "answer", "correct_answer": "answer", "correct option": "answer",
	"topic":       "topic",
	"explanation": "explanation", "why": "explanation",
}

// ParseQuestionCSV parses an uploaded question bank.
func ParseQuestionCSV(data []byte) (*ImportResult, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // Excel's BOM
	if !utf8.Valid(data) {
		return nil, errors.New("the file is not UTF-8 text; save it as CSV (UTF-8)")
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true

	header, err := reader.Read()
	if errors.Is(err, io.EOF) {
		return nil, ErrImportEmpty
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the header row: %v", err)
	}
	cols := map[string]int{}
	for i, name := range header {
		if key, ok := headerAliases[strings.ToLower(strings.TrimSpace(name))]; ok {
			if _, dup := cols[key]; !dup {
				cols[key] = i
			}
		}
	}
	for _, required := range []string{"question", "a", "b", "answer"} {
		if _, ok := cols[required]; !ok {
			return nil, fmt.Errorf("missing a %q column; expected question, option_a, option_b, option_c, option_d, answer", required)
		}
	}
	get := func(rec []string, key string) string {
		i, ok := cols[key]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	result := &ImportResult{Questions: []QuestionInput{}, Errors: []ImportRowError{}}
	rowNum := 1
	fail := func(row int, msg string) {
		result.Skipped++
		if len(result.Errors) < maxReportedRowErrors {
			result.Errors = append(result.Errors, ImportRowError{Row: row, Message: msg})
		}
	}
	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		rowNum++
		if err != nil {
			fail(rowNum, "this row could not be read")
			continue
		}
		blank := true
		for _, f := range rec {
			if strings.TrimSpace(f) != "" {
				blank = false
				break
			}
		}
		if blank {
			continue
		}
		if len(result.Questions)+result.Skipped >= MaxImportRows {
			return nil, fmt.Errorf("a file can hold at most %d questions", MaxImportRows)
		}
		text := get(rec, "question")
		if text == "" {
			fail(rowNum, "question text is empty")
			continue
		}
		if utf8.RuneCountInString(text) > maxQuestionTextLen {
			fail(rowNum, fmt.Sprintf("question is longer than %d characters", maxQuestionTextLen))
			continue
		}
		ans := strings.ToUpper(strings.TrimSpace(get(rec, "answer")))
		letters := []string{"a", "b", "c", "d"}
		var options []OptionInput
		correctIdx := -1
		bad := ""
		for _, l := range letters {
			t := get(rec, l)
			if t == "" {
				continue
			}
			if utf8.RuneCountInString(t) > maxOptionTextLen {
				bad = fmt.Sprintf("option %s is too long", strings.ToUpper(l))
				break
			}
			if strings.ToUpper(l) == ans {
				correctIdx = len(options)
			}
			options = append(options, OptionInput{OptionText: t})
		}
		switch {
		case bad != "":
			fail(rowNum, bad)
			continue
		case len(options) < 2:
			fail(rowNum, "needs at least two options")
			continue
		case len(ans) != 1 || ans < "A" || ans > "D":
			fail(rowNum, "answer must be A, B, C or D")
			continue
		case correctIdx < 0:
			fail(rowNum, fmt.Sprintf("answer %s points at an empty option", ans))
			continue
		}
		options[correctIdx].IsCorrect = true
		result.Questions = append(result.Questions, QuestionInput{
			QuestionText: text,
			Explanation:  get(rec, "explanation"),
			Topic:        get(rec, "topic"),
			Options:      options,
		})
	}
	if len(result.Questions) == 0 && result.Skipped == 0 {
		return nil, ErrImportEmpty
	}
	return result, nil
}
