package opslog

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
)

// storeKeys returns a Google Play service account key file and an App Store
// Connect .p8, shaped like the real ones (ADR-0031), and the base64 body of
// each private key.
func storeKeys(t *testing.T) (serviceAccount []byte, p8 string, secrets []string) {
	t.Helper()
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ek, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pk := func(k any) (string, string) {
		der, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			t.Fatal(err)
		}
		block := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
		lines := strings.Split(block, "\n")
		return block, lines[2] // a line from the middle of the base64
	}
	rsaPEM, rsaLine := pk(rk)
	p8, ecLine := pk(ek)
	serviceAccount, _ = json.Marshal(map[string]string{
		"type": "service_account", "project_id": "demo", "private_key_id": "0123456789abcdef", "private_key": rsaPEM,
		"client_email": "publisher@demo.iam.gserviceaccount.com", "token_uri": "https://oauth2.googleapis.com/token",
	})
	return serviceAccount, p8, []string{rsaLine, ecLine}
}

func TestStoreKeysAreRedactedInEveryForm(t *testing.T) {
	sa, p8, secrets := storeKeys(t)
	cut := sa[:len(sa)/2] // a truncated body: no END line, not valid JSON
	upload, _ := json.Marshal(map[string]any{"organizationId": "o1", "playServiceAccount": string(sa), "appStore": map[string]string{"issuerId": "i", "keyId": "K", "p8": p8}})
	cases := map[string]string{}
	cases["json key file"], _ = Body("application/json", sa, int64(len(sa)))
	cases["key file as text"], _ = Body("text/plain", sa, int64(len(sa)))
	cases["truncated key file"], _ = Body("application/json", cut, int64(len(sa)))
	cases["truncated key file as text"], _ = Body("text/plain", cut, int64(len(sa)))
	cases["key file inside a request"], _ = Body("application/json", upload, int64(len(upload)))
	cases["masked string"] = Mask(string(sa))
	for name, out := range cases {
		for _, s := range secrets {
			if strings.Contains(out, s) {
				t.Errorf("%s leaked key material: %s", name, out)
			}
		}
	}
	if !strings.Contains(cases["json key file"], "publisher@demo.iam.gserviceaccount.com") {
		t.Errorf("the client email, a safe hint, was masked: %s", cases["json key file"])
	}
}

func TestStoreJWTsAreMasked(t *testing.T) {
	jwt := "eyJhbGciOiJFUzI1NiIsImtpZCI6IkZBS0VLRVkxMjMiLCJ0eXAiOiJKV1QifQ.eyJpc3MiOiI2OWE2ZGU3MC0wMDAwIiwiYXVkIjoiYXBwc3RvcmVjb25uZWN0LXYxIn0.c2lnbmF0dXJlc2lnbmF0dXJl"
	if out := Mask("Authorization: Bearer " + jwt); strings.Contains(out, "eyJ") {
		t.Fatalf("masked = %s", out)
	}
}
