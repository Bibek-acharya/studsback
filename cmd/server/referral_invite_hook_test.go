package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"testing"

	"studsphere/backend/internal/auth"
	"studsphere/backend/internal/coins"
)

type stubAttribution struct {
	res coins.AttributionResult
	err error
}

func (s stubAttribution) ApplyReferral(context.Context, coins.Attribution) (coins.AttributionResult, error) {
	return s.res, s.err
}

func attributedStub() stubAttribution {
	return stubAttribution{res: coins.AttributionResult{Attributed: true, ReferralID: 900, ReferrerUserID: 7}}
}

var otpStudent = auth.ReferralSubject{Kind: auth.ReferralSubjectUser, ID: 50, Code: "K7M2QX9RT4", Path: "verify_otp"}

func TestInviteHookReceivesTheAttribution(t *testing.T) {
	var got [][3]uint
	a := &referralAttributorAdapter{svc: attributedStub(), onJoined: func(_ context.Context, referrer, referred, referral uint) error {
		got = append(got, [3]uint{referrer, referred, referral})
		return nil
	}}
	res, err := a.ApplyReferral(t.Context(), otpStudent)
	if err != nil || !res.Applied {
		t.Fatalf("got %+v, %v", res, err)
	}
	if len(got) != 1 || got[0] != [3]uint{7, 50, 900} {
		t.Fatalf("hook calls: %v", got)
	}
}

func TestInviteHookIsNotCalled(t *testing.T) {
	institution, provider, google, unknownPath := otpStudent, otpStudent, otpStudent, otpStudent
	institution.Kind = auth.ReferralSubjectInstitution
	provider.Kind = auth.ReferralSubjectProvider
	google.Path = "google_login"
	unknownPath.Path = ""
	for _, tc := range []struct {
		name    string
		stub    stubAttribution
		subject auth.ReferralSubject
	}{
		{"not attributed", stubAttribution{res: coins.AttributionResult{Reason: coins.AttributionAlreadyAttributed}}, otpStudent},
		{"attribution error", stubAttribution{err: errors.New("db down")}, otpStudent},
		{"institution", attributedStub(), institution},
		{"provider", attributedStub(), provider},
		{"google does not check verified_email", attributedStub(), google},
		{"unknown path", attributedStub(), unknownPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &referralAttributorAdapter{svc: tc.stub, onJoined: func(context.Context, uint, uint, uint) error {
				t.Error("hook was called")
				return nil
			}}
			_, _ = a.ApplyReferral(t.Context(), tc.subject)
		})
	}
}

func TestInviteHookFailureDoesNotTouchAttribution(t *testing.T) {
	const address = "secret-friend@example.com"
	for name, hook := range map[string]func(context.Context, uint, uint, uint) error{
		"error": func(context.Context, uint, uint, uint) error { return errors.New("boom " + address) },
		"panic": func(context.Context, uint, uint, uint) error { panic("boom " + address) },
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			log.SetOutput(&buf)
			defer log.SetOutput(os.Stderr)
			a := &referralAttributorAdapter{svc: attributedStub(), onJoined: hook}
			res, err := a.ApplyReferral(t.Context(), otpStudent)
			if err != nil || !res.Applied {
				t.Fatalf("got %+v, %v", res, err)
			}
			if !strings.Contains(buf.String(), "referral 900") || strings.Contains(buf.String(), address) {
				t.Fatalf("unexpected log output: %q", buf.String())
			}
		})
	}
}
