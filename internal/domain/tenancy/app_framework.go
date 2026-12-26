package tenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// FrameworkReactNative is the only framework that gets code updates,
// releases and runtimes (ADR-0030). The others use Data.
const FrameworkReactNative = "react_native"

// Frameworks are the values an app's framework can take.
var Frameworks = []string{FrameworkReactNative, "flutter", "native", "kotlin_multiplatform"}

var (
	// ErrReactNativeOnly refuses releases, runtimes and updates for an app that isn't React Native.
	ErrReactNativeOnly = errors.New("code updates, releases and runtimes are React Native only; ship this app's config, flags and resources with Data (`patchpilot data`)")
	// ErrFrameworkLocked refuses changing the framework of an app that already has code.
	ErrFrameworkLocked = errors.New("this app already has runtimes or updates, so it stays React Native")
)

func validFramework(f string) bool {
	for _, v := range Frameworks {
		if v == f {
			return true
		}
	}
	return false
}

// requireReactNative refuses code for an app that isn't React Native. It locks
// the app row FOR SHARE, so SetAppFramework can't change it until the caller commits.
func requireReactNative(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID) error {
	framework, err := q.LockAppFramework(ctx, tenantstore.LockAppFrameworkParams{OrgID: orgID, AppID: appID})
	if err != nil {
		return notFound(err, "lock app framework")
	}
	if framework != FrameworkReactNative {
		return ErrReactNativeOnly
	}
	return nil
}

// SetAppFramework changes an app's framework (owners and admins, audited).
// An app with runtimes or updates stays React Native.
func (s *Service) SetAppFramework(ctx context.Context, identityID, orgID, appID uuid.UUID, framework string) (App, error) {
	if !validFramework(framework) {
		return App{}, fmt.Errorf("%w: framework must be one of react_native, flutter, native, kotlin_multiplatform", ErrInvalidArgument)
	}
	var out App
	err := s.withMember(ctx, identityID, orgID, authz.AppsManage, "app.framework", func(q *tenantstore.Queries, m member) error {
		// Updating first takes the row lock, so code registered meanwhile is seen below.
		n, err := q.SetAppFramework(ctx, tenantstore.SetAppFrameworkParams{OrgID: orgID, AppID: appID, Framework: framework})
		if err != nil {
			return fmt.Errorf("set app framework: %w", err)
		}
		if n != 1 {
			return ErrNotFound
		}
		if framework != FrameworkReactNative {
			hasCode, err := q.AppHasCode(ctx, tenantstore.AppHasCodeParams{OrgID: orgID, AppID: appID})
			if err != nil {
				return fmt.Errorf("check app code: %w", err)
			}
			if hasCode {
				return ErrFrameworkLocked
			}
		}
		if err := audit(ctx, q, m, "app.framework", "success", "app", appID); err != nil {
			return err
		}
		out, err = loadApp(ctx, q, orgID, appID)
		return err
	})
	return out, err
}
