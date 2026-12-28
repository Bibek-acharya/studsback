package auth

import (
	"reflect"
	"testing"
)

// My Profile and onboarding each send only their own questions. Saving one used
// to erase the other.
func TestSavePreferencesKeepsAnswersItWasNotSent(t *testing.T) {
	s, _ := newAwardAuthService(t)
	userID := awardUser(t, s, "merge@example.com")
	save := func(flow string, answers map[string]interface{}) {
		t.Helper()
		if _, err := s.SavePreferences(userID, SavePreferencesRequest{
			PreferenceRole: "student", PreferenceFlow: flow, Preferences: answers,
		}); err != nil {
			t.Fatalf("SavePreferences(%s): %v", flow, err)
		}
	}

	save("onboarding", map[string]interface{}{
		"current_status": "bachelor",
		"district":       "Kaski",
		"goals":          []interface{}{"Find a job", `Quotes " and, commas`},
	})
	save("profile", map[string]interface{}{"target_level": "Bachelor"})
	// An explicit empty clears; a key with no column is ignored.
	save("onboarding", map[string]interface{}{"district": nil, "nonsense": "x"})

	user, err := s.repo.FindUserByID(userID)
	if err != nil {
		t.Fatal(err)
	}
	got := user.Preferences.Preferences
	want := got
	want.CurrentStatus, want.TargetLevel, want.District = "bachelor", "Bachelor", ""
	want.Goals = []string{"Find a job", `Quotes " and, commas`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("saved answers = %+v, want %+v", got, want)
	}
	if user.Email != "merge@example.com" {
		t.Errorf("email = %q, a preferences save must not touch it", user.Email)
	}
}
