package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

func TestMobileGrant(t *testing.T) {
	digest := sha256.Sum256([]byte("secret"))
	challenge := hex.EncodeToString(digest[:])
	if mobileChallenge("mobile."+challenge+".xyz") != challenge || mobileChallenge("web") != "" {
		t.Fatal("state")
	}
	ticket := saveMobileGrant(challenge, "code", true)
	if _, ok := redeemMobileGrant(ticket, "wrong"); ok {
		t.Fatal("verifier")
	}
	if g, ok := redeemMobileGrant(ticket, "secret"); !ok || g.code != "code" || !g.remember {
		t.Fatal("exchange")
	}
	if _, ok := redeemMobileGrant(ticket, "secret"); ok {
		t.Fatal("replay")
	}
	grants.Lock()
	grants.entries[ticket] = mobileGrant{challenge: challenge, expires: time.Now().Add(-time.Minute)}
	grants.Unlock()
	if _, ok := redeemMobileGrant(ticket, "secret"); ok {
		t.Fatal("expired")
	}
}
