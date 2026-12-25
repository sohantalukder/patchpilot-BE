package config

import (
	"errors"
	"strings"
)

// Paddle is the billing provider connection (ADR-0019 §5). Enabled is false
// when neither key is set: billing reads work and paid actions are unavailable.
type Paddle struct {
	Enabled       bool
	APIKey        string
	WebhookSecret string
	Sandbox       bool
}

// LoadPaddle reads PADDLE_API_KEY, PADDLE_WEBHOOK_SECRET and
// PADDLE_ENVIRONMENT (sandbox, the default, or production). Both keys or
// neither; the key must belong to the environment; development and test
// never talk to live Paddle.
func LoadPaddle(getenv func(string) string, env Env) (Paddle, error) {
	p := Paddle{APIKey: getenv("PADDLE_API_KEY"), WebhookSecret: getenv("PADDLE_WEBHOOK_SECRET")}
	if p.APIKey == "" && p.WebhookSecret == "" {
		return p, nil
	}
	p.Enabled = true
	var errs []error
	switch getenv("PADDLE_ENVIRONMENT") {
	case "", "sandbox":
		p.Sandbox = true
	case "production":
	default:
		errs = append(errs, errors.New("PADDLE_ENVIRONMENT must be sandbox or production"))
	}
	prefix := "pdl_live_apikey_"
	if p.Sandbox {
		prefix = "pdl_sdbx_apikey_"
	}
	if p.APIKey == "" || p.WebhookSecret == "" {
		errs = append(errs, errors.New("set both PADDLE_API_KEY and PADDLE_WEBHOOK_SECRET, or neither"))
	}
	if p.APIKey != "" && !strings.HasPrefix(p.APIKey, prefix) {
		errs = append(errs, errors.New("PADDLE_API_KEY doesn't belong to PADDLE_ENVIRONMENT"))
	}
	if p.WebhookSecret != "" && len(p.WebhookSecret) < 16 {
		errs = append(errs, errors.New("PADDLE_WEBHOOK_SECRET is too short"))
	}
	if env.LocalOnly() && !p.Sandbox {
		errs = append(errs, errors.New("development and test use the Paddle sandbox only"))
	}
	return p, errors.Join(errs...)
}
