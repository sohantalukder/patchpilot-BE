//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

func emailAlertsClient(srv *httptest.Server, p person) customerv1connect.EmailAlertsClient {
	return customerv1connect.NewEmailAlertsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// sentAlerts sends through Mailpit and remembers each alert by recipient.
type sentAlerts struct {
	mail *notify.SMTP
	mu   sync.Mutex
	to   map[string][]notify.Alert
}

func (s *sentAlerts) SendAlert(ctx context.Context, to string, a notify.Alert) error {
	s.mu.Lock()
	s.to[to] = append(s.to[to], a)
	s.mu.Unlock()
	return s.mail.SendAlert(ctx, to, a)
}

// TestEmailAlerts covers the ADR-0026 amendment: each member chooses their own
// alert emails among the types their role may see, a deployment change is
// emailed to those who chose it, and someone who left before the send gets nothing.
func TestEmailAlerts(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	startWorker(t)
	owner, dev, stranger := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Mail alerts").GetId()
	devMember := join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)

	got, err := emailAlertsClient(srv, dev).GetEmailAlerts(ctx, req(&customerv1.GetEmailAlertsRequest{OrganizationId: org}))
	if err != nil {
		t.Fatal(err)
	}
	avail := got.Msg.GetData().GetAvailable()
	if len(got.Msg.GetData().GetEventTypes()) != 0 || slices.Contains(avail, webhooks.QuotaThreshold) || slices.Contains(avail, webhooks.StoreSynced) ||
		!slices.Contains(avail, webhooks.DeploymentApprovalRequested) {
		t.Fatalf("a developer's choice = %v", got.Msg.GetData())
	}
	set := func(p person, types ...string) error {
		_, err := emailAlertsClient(srv, p).SetEmailAlerts(ctx, req(&customerv1.SetEmailAlertsRequest{OrganizationId: org, EventTypes: types}))
		return err
	}
	wantCode(t, "a developer choosing usage emails", set(dev, webhooks.QuotaThreshold), connect.CodeInvalidArgument)
	wantCode(t, "a stranger choosing emails", set(stranger, webhooks.DeploymentPaused), connect.CodeNotFound)
	if err := set(dev, webhooks.DeploymentPaused, webhooks.DeploymentPublished); err != nil {
		t.Fatal(err)
	}
	if err := set(owner, webhooks.DeploymentPaused, webhooks.QuotaThreshold); err != nil {
		t.Fatal(err)
	}

	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	depID := createDeployment(t, srv, s, s.update, "staging", 10000)["id"].(string)
	rollout(t, srv, s, depID, 10000)
	if _, err := deploymentClient(srv, owner).PauseDeployment(ctx, req(&customerv1.PauseDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: depID})); err != nil {
		t.Fatal(err)
	}
	// The developer leaves before the pause email goes out.
	if _, err := orgClient(srv, owner).RemoveMember(ctx, req(&customerv1.RemoveMemberRequest{OrganizationId: org, MemberId: devMember})); err != nil {
		t.Fatal(err)
	}

	mail, err := notify.LoadSMTP(func(k string) string {
		return map[string]string{"SMTP_URL": mailpitSMTP, "MAIL_FROM": "PatchPilot <no-reply@patchpilot.localhost>"}[k]
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	sent := &sentAlerts{mail: mail, to: map[string][]notify.Alert{}}
	since := time.Now().Add(-time.Second)
	if _, err := worker.DispatchEmailAlerts(ctx, pool(t, workerURL), worker.EmailAlerts{Mail: sent, ConsoleURL: "http://127.0.0.1:3000"}, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if len(sent.to[dev.Email]) != 0 {
		t.Fatalf("someone who left got %d alert emails", len(sent.to[dev.Email]))
	}
	alerts := sent.to[owner.Email]
	if len(alerts) != 1 || !strings.HasPrefix(alerts[0].Subject, "[Mail alerts] Deployment paused: ") ||
		alerts[0].Link != "http://127.0.0.1:3000/orgs/"+org+"/apps/"+s.app+"/deployments/"+depID {
		t.Fatalf("owner's alerts = %+v", alerts)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM email_alert_deliveries WHERE state = 'skipped'"); n != 2 {
		t.Fatalf("skipped emails = %d, want the developer's published and paused", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM email_alert_subscriptions"); n != 1 {
		t.Fatalf("subscriptions = %d; leaving should delete the developer's", n)
	}
	waitMail(t, owner.Email, "Deployment paused", since)
}

// waitMail waits until Mailpit has a message to `to` whose subject contains subject.
func waitMail(t *testing.T, to, subject string, since time.Time) {
	t.Helper()
	for range 40 {
		res := get(t, http.DefaultClient, mailpitAPI+"/search?query="+url.QueryEscape("to:"+to+" subject:\""+subject+"\""))
		var list struct {
			Messages []struct{ Created time.Time }
		}
		_ = json.NewDecoder(res.Body).Decode(&list)
		for _, m := range list.Messages {
			if m.Created.After(since) {
				return
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("no %q email to %s in Mailpit", subject, to)
}
