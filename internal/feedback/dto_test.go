package feedback

import (
	"strings"
	"testing"

	"github.com/gin-gonic/gin/binding"
)

func TestReviewLengthLimit(t *testing.T) {
	for _, tc := range []struct {
		length int
		ok     bool
	}{{500, true}, {501, false}} {
		text := strings.Repeat("é", tc.length) // the limit counts characters, not bytes
		for _, req := range []any{
			CreateTestimonialRequest{Designation: "Student", Rating: 5, Review: text},
			CreateFeedbackRequest{Rating: 5, Experience: text},
		} {
			if err := binding.Validator.ValidateStruct(req); (err == nil) != tc.ok {
				t.Errorf("%T with %d characters: err = %v", req, tc.length, err)
			}
		}
	}
}
