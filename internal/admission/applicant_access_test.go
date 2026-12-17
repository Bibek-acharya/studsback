package admission

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"studsphere/backend/internal/notification"
)

type silentNotifier struct{ notification.Notifier }

func (silentNotifier) Notify(context.Context, notification.NotifyRequest) error { return nil }

func applicantRouter(t *testing.T) (*gorm.DB, func(role string, userID uint, method string, id uint) int) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&User{}, &College{}, &Admission{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	auth := func(c *gin.Context) {
		var id uint
		fmt.Sscan(c.GetHeader("X-User"), &id)
		c.Set("user_id", id)
		c.Set("user_role", c.GetHeader("X-Role"))
		c.Next()
	}
	RegisterRoutes(r, auth, NewHandler(NewService(NewRepository(db), silentNotifier{})))
	return db, func(role string, userID uint, method string, id uint) int {
		req := httptest.NewRequest(method, fmt.Sprintf("/api/v1/admissions/%d", id), strings.NewReader(`{"statement":"changed by someone else"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User", fmt.Sprint(userID))
		req.Header.Set("X-Role", role)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
}

func TestApplicantRoutesRefuseOtherAccountTypesWithTheSameID(t *testing.T) {
	for _, role := range []string{"institution", "scholarship_provider"} {
		for _, method := range []string{"GET", "PUT", "DELETE"} {
			t.Run(role+"/"+method, func(t *testing.T) {
				db, call := applicantRouter(t)
				owner := uint(7)
				row := Admission{UserID: &owner, CollegeID: 1, ProgramName: "BSc", ProgramLevel: "Bachelor", StudentName: "A", StudentEmail: "a@b.c", StudentPhone: "1", Statement: "mine"}
				if err := db.Create(&row).Error; err != nil {
					t.Fatal(err)
				}
				code := call(role, 7, method, row.ID)
				if code < 400 {
					t.Errorf("%s with id 7 got %d on student 7's application", role, code)
				}
				var after Admission
				if err := db.First(&after, row.ID).Error; err != nil {
					t.Fatalf("the application is gone: %v", err)
				}
				if after.Statement != "mine" {
					t.Errorf("the application was changed to %q", after.Statement)
				}
			})
		}
	}
}

func TestStudentCannotTouchAnUnownedApplication(t *testing.T) {
	for _, method := range []string{"PUT", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			db, call := applicantRouter(t)
			row := Admission{CollegeID: 1, ProgramName: "BSc", ProgramLevel: "Bachelor", StudentName: "A", StudentEmail: "a@b.c", StudentPhone: "1", Statement: "mine"}
			db.Create(&row)
			if code := call("student", 9, method, row.ID); code < 400 {
				t.Errorf("got %d on an application nobody owns", code)
			}
		})
	}
}

func TestOwnerStillReadsUpdatesAndDeletes(t *testing.T) {
	db, call := applicantRouter(t)
	owner := uint(7)
	row := Admission{UserID: &owner, CollegeID: 1, ProgramName: "BSc", ProgramLevel: "Bachelor", StudentName: "A", StudentEmail: "a@b.c", StudentPhone: "1"}
	db.Create(&row)
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if code := call("student", 7, method, row.ID); code != http.StatusOK {
			t.Fatalf("%s as owner: %d", method, code)
		}
	}
}
