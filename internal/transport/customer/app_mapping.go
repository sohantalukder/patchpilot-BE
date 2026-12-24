package customer

import (
	"time"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
)

// appJSON maps a domain app to its REST shape.
func appJSON(a tenancy.App) App {
	out := App{Id: a.ID, Name: a.Name, Slug: a.Slug, Framework: AppFramework(a.Framework), CreateTime: utc(a.CreatedAt)}
	if id, ok := a.Platforms["android"]; ok {
		out.Platforms.Android = &id
	}
	if id, ok := a.Platforms["ios"]; ok {
		out.Platforms.Ios = &id
	}
	if a.Channels != nil {
		channels := make([]Channel, 0, len(a.Channels))
		for _, c := range a.Channels {
			channels = append(channels, Channel{Id: c.ID, Name: c.Name, Protected: c.Protected, CreateTime: utc(c.CreatedAt)})
		}
		out.Channels = &channels
	}
	return out
}

// releaseJSON maps a domain release to its REST shape.
func releaseJSON(r tenancy.Release) Release {
	return Release{
		Id: r.ID, Platform: Platform(r.Platform), Version: r.Version, Build: r.Build, RuntimeId: r.RuntimeID,
		Fingerprint: r.Fingerprint, CreatedBy: ReleaseCreatedBy(r.CreatedBy), CreateTime: utc(r.CreatedAt),
	}
}

// utc is the timestamp format of every REST response: UTC, whole seconds.
func utc(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }
