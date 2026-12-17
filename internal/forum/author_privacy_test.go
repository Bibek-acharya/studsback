package forum

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPostResponseDoesNotExposeAuthorEmail(t *testing.T) {
	post := ForumPost{
		ID:     1,
		UserID: 7,
		User:   User{ID: 7, FirstName: "Asha", LastName: "Rai", Email: "asha@private.example"},
	}
	body, err := json.Marshal(mapPostToResponse(post))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "asha@private.example") || strings.Contains(string(body), `"email"`) {
		t.Fatalf("post response exposes the author's email: %s", body)
	}
	if !strings.Contains(string(body), `"first_name":"Asha"`) {
		t.Fatalf("post response lost the author's name: %s", body)
	}
}
