package config

import (
	"errors"
	"net/url"
	"strings"
)

// Storage is an S3-compatible object store connection with one service's own
// credential (ADR-0006, ADR-0013): R2 in production, SeaweedFS locally.
type Storage struct {
	Endpoint        string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	// StagingBucket and VerifiedBucket are empty for services that don't use them.
	StagingBucket  string
	VerifiedBucket string
}

// LoadStorage reads S3_ENDPOINT, S3_REGION (default "auto", as R2 expects),
// S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY, plus S3_STAGING_BUCKET and
// S3_VERIFIED_BUCKET for the buckets the service uses. Outside development
// and test the endpoint must use https and the secret must not be a local placeholder.
func LoadStorage(getenv func(string) string, env Env, staging, verified bool) (Storage, error) {
	s := Storage{
		Endpoint: getenv("S3_ENDPOINT"), Region: defaultString(getenv("S3_REGION"), "auto"),
		AccessKeyID: getenv("S3_ACCESS_KEY_ID"), SecretAccessKey: getenv("S3_SECRET_ACCESS_KEY"),
	}
	required := map[string]string{"S3_ACCESS_KEY_ID": s.AccessKeyID, "S3_SECRET_ACCESS_KEY": s.SecretAccessKey}
	if staging {
		s.StagingBucket = getenv("S3_STAGING_BUCKET")
		required["S3_STAGING_BUCKET"] = s.StagingBucket
	}
	if verified {
		s.VerifiedBucket = getenv("S3_VERIFIED_BUCKET")
		required["S3_VERIFIED_BUCKET"] = s.VerifiedBucket
	}
	var errs []error
	for _, name := range []string{"S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_STAGING_BUCKET", "S3_VERIFIED_BUCKET"} {
		if v, ok := required[name]; ok && v == "" {
			errs = append(errs, errors.New(name+" is required"))
		}
	}
	u, err := url.Parse(s.Endpoint)
	switch {
	case s.Endpoint == "":
		errs = append(errs, errors.New("S3_ENDPOINT is required"))
	case err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "":
		errs = append(errs, errors.New("S3_ENDPOINT must be an http(s) URL with only a scheme and host"))
	case !env.LocalOnly() && u.Scheme != "https":
		errs = append(errs, errors.New("S3_ENDPOINT must use https outside development and test"))
	}
	if !env.LocalOnly() && strings.Contains(s.SecretAccessKey, localPasswordMarker) {
		errs = append(errs, errors.New("S3_SECRET_ACCESS_KEY is a local development secret"))
	}
	return s, errors.Join(errs...)
}
