package coins

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// The /access route is the catalogue for every signed-in student, so it has to
// narrow by the same list query the public route does. It used to read only
// page/limit, which meant a Past Questions page listed the whole catalogue.
func TestCatalogueFiltersFromQueryReadsTheListQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name string
		url  string
		want CatalogueFilters
	}{
		{
			name: "every list parameter is carried",
			url:  "/api/v1/study-resources/access?type=past-questions&q=physics&course=BCA&year=2081",
			want: CatalogueFilters{
				Type:   "past-questions",
				Search: "physics",
				Course: "BCA",
				Year:   "2081",
			},
		},
		{
			name: "no query means no narrowing",
			url:  "/api/v1/study-resources/access",
			want: CatalogueFilters{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", tc.url, nil)

			if got := catalogueFiltersFromQuery(c); got != tc.want {
				t.Errorf("filters = %+v, want %+v", got, tc.want)
			}
		})
	}
}
