package studyresources

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"studsphere/backend/internal/shared/middleware"
)

type savedRow struct {
	ID       uint
	UserID   uint
	ItemID   uint
	ItemType string
}

func (savedRow) TableName() string { return "bookmarks" }

func savedServer(t *testing.T, userID uint) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&StudyResource{}, &savedRow{}); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	auth := func(c *gin.Context) {
		c.Set("user_id", userID)
		c.Set("user_role", "user")
		c.Next()
	}
	RegisterRoutes(r, auth, middleware.RequireRole("superadmin"), NewHandler(NewService(NewRepository(db))))
	return r, db
}

func seedResource(t *testing.T, db *gorm.DB, title, typ string, published bool) uint {
	t.Helper()
	res := submittedUpload()
	res.Title, res.ResourceType = title, typ
	res.IsPublished = true
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
	if !published {
		db.Model(&StudyResource{}).Where("id = ?", res.ID).UpdateColumn("is_published", false)
	}
	return res.ID
}

func savedTitles(t *testing.T, body []byte) []string {
	t.Helper()
	var out struct {
		Data struct {
			Items []struct {
				Title string `json:"title"`
			} `json:"study_resources"`
			Total int `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	titles := []string{}
	for _, i := range out.Data.Items {
		titles = append(titles, i.Title)
	}
	return titles
}

func TestSavedListsOnlyMyPublishedBookmarksOfTheType(t *testing.T) {
	r, db := savedServer(t, 7)
	mine := seedResource(t, db, "My notes", TypeStudyNotes, true)
	draft := seedResource(t, db, "Draft notes", TypeStudyNotes, false)
	paper := seedResource(t, db, "Past paper", TypePastQuestions, true)
	others := seedResource(t, db, "Their notes", TypeStudyNotes, true)
	unsaved := seedResource(t, db, "Unsaved notes", TypeStudyNotes, true)
	_ = unsaved
	db.Create(&savedRow{UserID: 7, ItemID: mine, ItemType: "study-resource"})
	db.Create(&savedRow{UserID: 7, ItemID: draft, ItemType: "study-resource"})
	db.Create(&savedRow{UserID: 7, ItemID: paper, ItemType: "study-resource"})
	db.Create(&savedRow{UserID: 8, ItemID: others, ItemType: "study-resource"})
	db.Create(&savedRow{UserID: 7, ItemID: unsaved, ItemType: "college"}) // wrong bookmark type

	w := callRoute(r, "GET", "/api/v1/study-resources/saved?type=study-notes")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	got := savedTitles(t, w.Body.Bytes())
	if len(got) != 1 || got[0] != "My notes" {
		t.Fatalf("saved notes = %v, want [My notes]", got)
	}

	all := savedTitles(t, callRoute(r, "GET", "/api/v1/study-resources/saved").Body.Bytes())
	if len(all) != 2 {
		t.Fatalf("saved without type = %v, want My notes + Past paper", all)
	}
}

func TestSavedRequiresASession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	deny := func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }
	reads, approval := approvalFixture(t, &countingGrant{})
	RegisterRoutes(r, deny, middleware.RequireRole("superadmin"), NewHandler(reads).WithApproval(approval))
	if w := callRoute(r, "GET", "/api/v1/study-resources/saved"); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous saved = %d, want 401", w.Code)
	}
}
