package play

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"

	"golang.org/x/oauth2/google"
	"golang.org/x/oauth2/jwt"
	"google.golang.org/api/androidpublisher/v3"
)

// parseCredentials accepts a Google service account key file only. Its
// errors never quote the file.
func parseCredentials(b []byte) (*jwt.Config, error) {
	var f struct {
		Type        string `json:"type"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%w: not a JSON key file", ErrBadCredential)
	}
	if f.Type != "service_account" {
		return nil, fmt.Errorf("%w: type must be service_account", ErrBadCredential)
	}
	if f.ClientEmail == "" {
		return nil, fmt.Errorf("%w: client_email is missing", ErrBadCredential)
	}
	if !isRSAKey(f.PrivateKey) {
		return nil, fmt.Errorf("%w: private_key is not an RSA private key", ErrBadCredential)
	}
	conf, err := google.JWTConfigFromJSON(b, androidpublisher.AndroidpublisherScope)
	if err != nil {
		return nil, fmt.Errorf("%w: unreadable key file", ErrBadCredential)
	}
	return conf, nil
}

func isRSAKey(p string) bool {
	block, _ := pem.Decode([]byte(p))
	if block == nil {
		return false
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		_, ok := k.(*rsa.PrivateKey)
		return ok
	}
	_, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	return err == nil
}
