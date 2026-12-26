package identity

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTurningTheCodeOffSkipsItOnlyOnOrdinarySignIns(t *testing.T) {
	svc, store, sent := codeService(t, Claims{Email: "dev@example.test", AuthTime: authTime})
	store.codeOff = true
	s := signInWith(t, svc)
	if s.Pending || len(sent.codes) != 0 {
		t.Fatalf("ordinary sign-in with the code off: %+v, %d codes", s, len(sent.codes))
	}
	if at := store.sessions[string(hashSecret(s.Token))]; !at.IsZero() {
		t.Fatalf("auth_time = %v; a sign-in without a second factor may not step up", at)
	}
	_, state, err := svc.StartLogin(context.Background(), "/orgs", LoginReauth)
	if err != nil {
		t.Fatal(err)
	}
	up, err := svc.CompleteLogin(context.Background(), Callback{State: state, Code: "c", BoundState: state})
	if err != nil || !up.Pending || len(sent.codes) != 1 {
		t.Fatalf("step-up with the code off: %+v, %v, %d codes; want a code", up, err, len(sent.codes))
	}
}

func TestTurningTheCodeOffNeedsARecentSecondFactor(t *testing.T) {
	svc, store, _ := codeService(t, Claims{})
	ctx := context.Background()
	for _, at := range []time.Time{{}, time.Now().Add(-turnOffWindow - time.Minute)} {
		if err := svc.SetEmailCode(ctx, Identity{AuthTime: at}, false); !errors.Is(err, ErrRecentSignIn) {
			t.Fatalf("auth_time %v: %v", at, err)
		}
	}
	if err := svc.SetEmailCode(ctx, Identity{AuthTime: time.Now()}, false); err != nil || !store.codeOff {
		t.Fatalf("off: %v, stored %v", err, store.codeOff)
	}
	if err := svc.SetEmailCode(ctx, Identity{}, true); err != nil || store.codeOff {
		t.Fatalf("on without a recent sign-in: %v, stored off %v", err, store.codeOff)
	}
	if got := store.events[len(store.events)-2:]; got[0] != "account.email_code_off:success" || got[1] != "account.email_code_on:success" {
		t.Fatalf("events %v", got)
	}
	off := NewService(store, stubProvider{}, CustomerTimeouts)
	if err := off.SetEmailCode(ctx, Identity{AuthTime: time.Now()}, false); !errors.Is(err, ErrCodesOff) {
		t.Fatalf("codes off on the server: %v", err)
	}
}
