package mocktests

import (
	"strings"
	"testing"
)

const goodCSV = "question,option_a,option_b,option_c,option_d,answer,topic,explanation\n" +
	"What is 2+2?,3,4,5,6,B,Arithmetic,Basic sum\n" +
	"\"Capital, of Nepal?\",Pokhara,Kathmandu,,,b,,\n"

func TestParseQuestionCSVHappyPath(t *testing.T) {
	res, err := ParseQuestionCSV([]byte("\xef\xbb\xbf" + goodCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Questions) != 2 || res.Skipped != 0 {
		t.Fatalf("got %d questions, %d skipped, %v", len(res.Questions), res.Skipped, res.Errors)
	}
	q := res.Questions[0]
	if q.Topic != "Arithmetic" || q.Explanation != "Basic sum" || len(q.Options) != 4 || !q.Options[1].IsCorrect || q.Options[0].IsCorrect {
		t.Fatalf("q0 = %+v", q)
	}
	q2 := res.Questions[1]
	if q2.QuestionText != "Capital, of Nepal?" || len(q2.Options) != 2 || !q2.Options[1].IsCorrect {
		t.Fatalf("q1 = %+v", q2)
	}
}

func TestParseQuestionCSVReportsBadRowsAndKeepsGoodOnes(t *testing.T) {
	csv := "Question,A,B,C,D,Answer\n" +
		"ok,1,2,,,A\n" +
		",1,2,,,A\n" + // empty question (row 3)
		"one option,1,,,,A\n" + // row 4
		"bad answer,1,2,,,E\n" + // row 5
		"empty target,1,2,,,C\n" + // row 6
		"\n" +
		"ok2,1,2,3,4,D\n"
	res, err := ParseQuestionCSV([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Questions) != 2 || res.Skipped != 4 {
		t.Fatalf("questions=%d skipped=%d errs=%v", len(res.Questions), res.Skipped, res.Errors)
	}
	rows := []int{}
	for _, e := range res.Errors {
		rows = append(rows, e.Row)
	}
	want := []int{3, 4, 5, 6}
	for i, r := range want {
		if rows[i] != r {
			t.Fatalf("error rows = %v, want %v", rows, want)
		}
	}
}

func TestParseQuestionCSVRejectsBadFiles(t *testing.T) {
	if _, err := ParseQuestionCSV([]byte("")); err == nil {
		t.Fatal("empty file accepted")
	}
	if _, err := ParseQuestionCSV([]byte("foo,bar\n1,2\n")); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing columns: %v", err)
	}
	if _, err := ParseQuestionCSV([]byte("question,a,b,answer\n")); err != ErrImportEmpty {
		t.Fatalf("header only: %v", err)
	}
	if _, err := ParseQuestionCSV([]byte{0xff, 0xfe, 0x00}); err == nil {
		t.Fatal("non-UTF-8 accepted")
	}
}

func TestParseQuestionCSVCapsRows(t *testing.T) {
	var b strings.Builder
	b.WriteString("question,a,b,answer\n")
	for i := 0; i <= MaxImportRows; i++ {
		b.WriteString("q,1,2,A\n")
	}
	if _, err := ParseQuestionCSV([]byte(b.String())); err == nil {
		t.Fatal("over-cap file accepted")
	}
}
