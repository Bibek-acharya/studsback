package institution

import "testing"

func TestUploadKey(t *testing.T) {
	cases := map[string]string{
		"/uploads/events/a.png":                        "events/a.png",
		"https://cdn.example/a.png":                    "",
		"/uploads/../private/x.mp4":                    "",
		"/uploads/":                                    "",
		"https://ai.studsphere.com/uploads/news/1.jpg": "news/1.jpg",
		"https://evil.com/uploads/news/1.jpg":          "",
		"":                                             "",
	}
	for in, want := range cases {
		if got := uploadKey(in); got != want {
			t.Errorf("uploadKey(%q) = %q, want %q", in, got, want)
		}
	}
}
