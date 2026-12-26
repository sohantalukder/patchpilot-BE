package identity

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"testing"
	"time"
)

func signInWith(t *testing.T, svc *Service) Session {
	t.Helper()
	raw, state, err := svc.StartLogin(context.Background(), "/orgs", LoginNormal)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	if u.Query().Get("state") != state {
		t.Fatal("state mismatch")
	}
	s, err := svc.CompleteLogin(context.Background(), Callback{State: state, Code: "c", BoundState: state})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var authTime = time.Unix(1798000000, 0)

func TestStepUpKeepsAuthTimeOnlyWithASecondFactor(t *testing.T) {
	for _, c := range []struct {
		twoFactor, need, keep bool
	}{{false, true, false}, {true, true, true}, {false, false, true}} {
		store := newMemStore()
		svc := NewService(store, stubProvider{Claims{Email: "dev@example.test", AuthTime: authTime, TwoFactor: c.twoFactor}}, CustomerTimeouts)
		svc.SetStepUpNeedsSecondFactor(c.need)
		s := signInWith(t, svc)
		if got := !store.sessions[string(hashSecret(s.Token))].IsZero(); got != c.keep {
			t.Errorf("two-factor %v, need %v: auth_time kept = %v, want %v", c.twoFactor, c.need, got, c.keep)
		}
	}
}

func codeService(t *testing.T, claims Claims) (*Service, *memStore, *capturedCodes) {
	store, sent := newMemStore(), &capturedCodes{}
	svc := NewService(store, stubProvider{claims}, CustomerTimeouts)
	svc.SetStepUpNeedsSecondFactor(true)
	svc.RequireEmailCodes(EmailCodes{Store: store, Sender: sent})
	return svc, store, sent
}

func TestEmailCodeFinishesASignInWithoutAnAppFactor(t *testing.T) {
	svc, store, sent := codeService(t, Claims{Email: "dev@example.test", AuthTime: authTime})
	s := signInWith(t, svc)
	if !s.Pending || len(store.sessions) != 0 {
		t.Fatalf("session = %+v, sessions %d; want pending and none issued", s, len(store.sessions))
	}
	if !regexp.MustCompile(`^\d{6}$`).MatchString(sent.last()) {
		t.Fatalf("code %q", sent.last())
	}
	info, err := svc.PendingEmailCode(context.Background(), s.Token)
	if err != nil || info.Email != "d•••@example.test" || info.AttemptsLeft != 5 || info.ResendsLeft != 3 {
		t.Fatalf("info = %+v, %v", info, err)
	}
	done, _, err := svc.VerifyEmailCode(context.Background(), s.Token, sent.last())
	if err != nil || done.ReturnTo != "/orgs" {
		t.Fatalf("verify: %+v, %v", done, err)
	}
	if at := store.sessions[string(hashSecret(done.Token))]; !at.Equal(authTime) {
		t.Fatalf("session auth_time = %v; the emailed code is the second factor", at)
	}
	if _, _, err := svc.VerifyEmailCode(context.Background(), s.Token, sent.last()); !errors.Is(err, ErrPendingGone) {
		t.Fatalf("second use: %v", err)
	}
}

func TestAnAppFactorSkipsTheEmailCode(t *testing.T) {
	svc, _, sent := codeService(t, Claims{Email: "dev@example.test", AuthTime: authTime, TwoFactor: true})
	if s := signInWith(t, svc); s.Pending || len(sent.codes) != 0 {
		t.Fatalf("session %+v, codes %v", s, sent.codes)
	}
}

func TestWrongCodesRunOut(t *testing.T) {
	svc, _, sent := codeService(t, Claims{Email: "dev@example.test"})
	s := signInWith(t, svc)
	wrong := "000000"
	if sent.last() == wrong {
		wrong = "111111"
	}
	for i := 4; i >= 0; i-- {
		_, left, err := svc.VerifyEmailCode(context.Background(), s.Token, wrong)
		if !errors.Is(err, ErrCodeWrong) || left != i {
			t.Fatalf("attempt: left %d err %v, want %d", left, err, i)
		}
	}
	if _, _, err := svc.VerifyEmailCode(context.Background(), s.Token, sent.last()); !errors.Is(err, ErrPendingGone) {
		t.Fatalf("right code after five wrong ones: %v", err)
	}
}

func TestResendIsSpacedAndReplacesTheCode(t *testing.T) {
	svc, store, sent := codeService(t, Claims{Email: "dev@example.test"})
	s := signInWith(t, svc)
	if err := svc.ResendEmailCode(context.Background(), s.Token); !errors.Is(err, ErrResendTooSoon) {
		t.Fatalf("immediate resend: %v", err)
	}
	first := sent.last()
	for _, p := range store.pending {
		p.lastSent = time.Now().Add(-time.Minute)
	}
	if err := svc.ResendEmailCode(context.Background(), s.Token); err != nil {
		t.Fatal(err)
	}
	if first != sent.last() {
		if _, _, err := svc.VerifyEmailCode(context.Background(), s.Token, first); !errors.Is(err, ErrCodeWrong) {
			t.Fatalf("old code after resend: %v", err)
		}
	}
	if _, _, err := svc.VerifyEmailCode(context.Background(), s.Token, sent.last()); err != nil {
		t.Fatalf("new code: %v", err)
	}
}

func TestNoVerifiedEmailRefusesTheSignIn(t *testing.T) {
	svc, _, _ := codeService(t, Claims{})
	raw, state, _ := svc.StartLogin(context.Background(), "/", LoginNormal)
	_ = raw
	if _, err := svc.CompleteLogin(context.Background(), Callback{State: state, Code: "c", BoundState: state}); !errors.Is(err, ErrNoVerifiedEmail) {
		t.Fatalf("err = %v", err)
	}
}

func TestMaskEmail(t *testing.T) {
	for in, want := range map[string]string{"dev@example.test": "d•••@example.test", "@x": "your email", "": "your email"} {
		if got := MaskEmail(in); got != want {
			t.Errorf("MaskEmail(%q) = %q", in, got)
		}
	}
}
