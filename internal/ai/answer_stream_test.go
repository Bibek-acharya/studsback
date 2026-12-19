package ai

import "testing"

func TestAnswerStreamExtractor(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", `{"answer":"Hello","sources":[]}`, "Hello"},
		{"escapes", `{"answer":"a \"quote\" and \\ slash\nnext\ttab","sources":[]}`, "a \"quote\" and \\ slash\nnext\ttab"},
		{"unicode escape", `{"answer":"\u0928\u092e\u0938\u094d\u0924\u0947"}`, "नमस्ते"},
		{"raw multibyte", `{"answer":"नेपाली"}`, "नेपाली"},
		{"surrogate pair", `{"answer":"\uD83D\uDE00"}`, "😀"},
		{"key after other fields", `{"sources":["College: X"],"answer":"After"}`, "After"},
		{"ignores text after the answer", `{"answer":"one","sources":["two"]}`, "one"},
		{"whitespace around the value", `{"answer" :  "Spaced" }`, "Spaced"},
		{"no answer key", `{"sources":["x"]}`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got string
			var e answerStreamExtractor
			// Feed one byte at a time: every split point must be handled.
			for i := 0; i < len(c.in); i++ {
				got += e.feed(c.in[i : i+1])
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
