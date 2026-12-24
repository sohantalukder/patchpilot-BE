package artifacts

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestValidate(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	ok := []struct {
		kind Kind
		size int64
	}{{HermesBundle, 1}, {HermesBundle, MaxBundleBytes}, {Asset, MaxAssetBytes}}
	for _, tt := range ok {
		if err := Validate(tt.kind, digest, tt.size); err != nil {
			t.Errorf("Validate(%s, %d) = %v", tt.kind, tt.size, err)
		}
	}
	bad := []struct {
		name   string
		kind   Kind
		digest string
		size   int64
	}{
		{"unknown kind", "apk", digest, 10},
		{"empty", Asset, digest, 0},
		{"bundle too big", HermesBundle, digest, MaxBundleBytes + 1},
		{"asset too big", Asset, digest, MaxAssetBytes + 1},
		{"uppercase digest", Asset, strings.ToUpper(digest), 10},
		{"short digest", Asset, digest[:63], 10},
		{"non-hex digest", Asset, strings.Repeat("zz", 32), 10},
	}
	for _, tt := range bad {
		if err := Validate(tt.kind, tt.digest, tt.size); err == nil {
			t.Errorf("%s: Validate accepted it", tt.name)
		}
	}
}

func TestKeysAreTenantScoped(t *testing.T) {
	org, id := uuid.New(), uuid.New()
	digest := strings.Repeat("0f", 32)
	if got, want := VerifiedKey(org, digest), "org/"+org.String()+"/sha256/"+digest; got != want {
		t.Errorf("VerifiedKey = %q, want %q", got, want)
	}
	if got := StagingKey(org, id); !strings.HasPrefix(got, "uploads/"+org.String()+"/") || !strings.HasSuffix(got, id.String()) {
		t.Errorf("StagingKey = %q", got)
	}
}
