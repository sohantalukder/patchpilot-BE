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
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/contact"
	"github.com/sohantalukder/patchpilot/internal/domain/contact/intake"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/transport/customer"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

const siteOrigin = "http://127.0.0.1:3002"

// contactServer serves the customer surface with the contact form on, as pp_customer_api.
func contactServer(t *testing.T, limits ratelimit.Checker) *httptest.Server {
	t.Helper()
	p := pool(t, customerURL)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := httpx.NewRouter(log, testSink(t, customerURL, "customer-api"))
	customer.Mount(r, customer.Deps{Health: httpx.Health{Log: log, Ready: p}, PublicOrigin: customerOrigin, Limits: limits,
		Contact: customer.ContactSetup{SiteOrigin: siteOrigin, Service: intake.NewService(p, inserter(t, p), []byte("contact-ip-hash-key-local-dev-only-0001"))}})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// contactMail sends through the dev stack's Mailpit.
func contactMail(t *testing.T, srv *httptest.Server) worker.ContactMail {
	t.Helper()
	mail, err := notify.LoadSMTP(func(k string) string {
		return map[string]string{"SMTP_URL": mailpitSMTP, "MAIL_FROM": "PatchPilot <no-reply@patchpilot.localhost>"}[k]
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	return worker.ContactMail{Mail: mail, ConfirmURL: srv.URL + "/v1/contact/confirm", ReplyTo: "PatchPilot support <support@patchpilot.localhost>"}
}

func contactEmail() string { return "visitor-" + strings.ToLower(randomSuffix()) + "@example.test" }

func contactForm(email, website string) string {
	b, _ := json.Marshal(map[string]string{"name": "Ada Visitor", "email": email, "topic": "sales", "message": "Secret pricing question 42", "website": website})
	return string(b)
}

func postContactForm(t *testing.T, srv *httptest.Server, origin, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/contact", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(b, &env)
	return res.StatusCode, string(env.Data)
}

func confirmLink(t *testing.T, srv *httptest.Server, token string) string {
	t.Helper()
	res, err := noRedirect.Get(srv.URL + "/v1/contact/confirm?token=" + url.QueryEscape(token))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("confirm = %d, want 303", res.StatusCode)
	}
	return res.Header.Get("Location")
}

func countContact(t *testing.T, where string, args ...any) int {
	t.Helper()
	var n int
	if err := pool(t, ownerURL).QueryRow(context.Background(), "SELECT count(*) FROM contact_requests WHERE "+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// mailpitMessage waits for the newest message to `to` and returns its text and Reply-To addresses.
func mailpitMessage(t *testing.T, to string) (text string, replyTo []string) {
	t.Helper()
	for range 40 {
		res := get(t, http.DefaultClient, mailpitAPI+"/search?query="+url.QueryEscape("to:"+to))
		var list struct{ Messages []struct{ ID string } }
		_ = json.NewDecoder(res.Body).Decode(&list)
		if len(list.Messages) > 0 {
			res := get(t, http.DefaultClient, mailpitAPI+"/message/"+list.Messages[0].ID)
			var m struct {
				Text    string
				ReplyTo []struct{ Address string }
			}
			_ = json.NewDecoder(res.Body).Decode(&m)
			for _, a := range m.ReplyTo {
				replyTo = append(replyTo, a.Address)
			}
			return m.Text, replyTo
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("no email to %s", to)
	return "", nil
}

// TestContactSubmitConfirmOnce: a request is stored pending with a hashed
// address, its email carries a link and not the message, the link confirms
// it once, and customer-api cannot read it back.
func TestContactSubmitConfirmOnce(t *testing.T) {
	ctx := context.Background()
	srv := contactServer(t, testLimits(t))
	email := contactEmail()
	status, body := postContactForm(t, srv, siteOrigin, contactForm(strings.ToUpper(email), ""))
	if status != 202 || body != `{"status":"check_email"}` {
		t.Fatalf("submit = %d %s", status, body)
	}
	logged, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/contact", strings.NewReader(contactForm(contactEmail(), "")))
	logged.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(logged)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	var reqBody string
	var reqSize int64
	waitRow(t, "SELECT request_body, request_bytes FROM ops.request_logs WHERE request_id = $1", []any{res.Header.Get("X-Request-Id")}, &reqBody, &reqSize)
	if reqBody != "" || reqSize == 0 {
		t.Errorf("request log kept the contact form: %q (%d bytes)", reqBody, reqSize)
	}
	if code, _ := postContactForm(t, srv, "https://evil.example", contactForm(email, "")); code != 403 {
		t.Errorf("another origin = %d, want 403", code)
	}
	var id uuid.UUID
	var ipHash []byte
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT id, ip_hash FROM contact_requests WHERE email = $1 AND state = 'pending'", email).Scan(&id, &ipHash); err != nil {
		t.Fatalf("pending request with a lowercased email: %v", err)
	}
	if len(ipHash) != 32 || strings.Contains(string(ipHash), "127.0.0.1") {
		t.Errorf("ip_hash = %x, want a 32-byte HMAC", ipHash)
	}
	var jobs int
	_ = pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM river.river_job WHERE kind = 'contact_confirm_email' AND args->>'request_id' = $1", id.String()).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("%d confirmation jobs queued, want 1", jobs)
	}

	if err := worker.SendContactConfirm(ctx, pool(t, workerURL), contactMail(t, srv), id); err != nil {
		t.Fatal(err)
	}
	text, _ := mailpitMessage(t, email)
	if strings.Contains(text, "Secret pricing question") {
		t.Error("the confirmation email echoes the message")
	}
	token := regexp.MustCompile(`token=([A-Za-z0-9_-]{43})`).FindStringSubmatch(text)
	if token == nil {
		t.Fatalf("no link in %q", text)
	}
	if got := confirmLink(t, srv, token[1]); got != siteOrigin+"/contact/confirmed" {
		t.Errorf("confirm redirects to %q", got)
	}
	if countContact(t, "id = $1 AND state = 'open' AND confirmed_at IS NOT NULL AND confirm_token_hash IS NULL", id) != 1 {
		t.Error("the request is not open after confirming")
	}
	if got := confirmLink(t, srv, token[1]); got != siteOrigin+"/contact/confirmed?status=expired" {
		t.Errorf("replayed link redirects to %q, want the expired page", got)
	}
	for _, q := range []string{"SELECT count(*) FROM contact_requests", "SELECT count(*) FROM contact_replies"} {
		var n int
		if err := pool(t, customerURL).QueryRow(ctx, q).Scan(&n); sqlState(err) != insufficientPrivilege {
			t.Errorf("customer-api %q: err = %v, want permission denied", q, err)
		}
	}
	if _, err := pool(t, customerURL).Exec(ctx, "INSERT INTO contact_requests (email, name, topic, message, state) VALUES ('a@b.co', 'a', 'other', 'x', 'open')"); sqlState(err) != insufficientPrivilege {
		t.Errorf("customer-api inserting an open request: err = %v, want permission denied", err)
	}
}

// TestContactHoneypotStoresNothing: a filled honeypot gets the usual answer and no row.
func TestContactHoneypotStoresNothing(t *testing.T) {
	srv := contactServer(t, testLimits(t))
	email := contactEmail()
	status, body := postContactForm(t, srv, "", contactForm(email, "https://spam.example"))
	if status != 202 || body != `{"status":"check_email"}` {
		t.Fatalf("honeypot = %d %s, want the usual 202", status, body)
	}
	if n := countContact(t, "email = $1", email); n != 0 {
		t.Errorf("stored %d requests from a bot", n)
	}
}

// TestContactLimits: 5 an hour per client, 3 a day per address (silently).
func TestContactLimits(t *testing.T) {
	srv := contactServer(t, testLimits(t))
	for i := range 5 {
		if status, _ := postContactForm(t, srv, "", contactForm(contactEmail(), "")); status != 202 {
			t.Fatalf("request %d = %d, want 202", i+1, status)
		}
	}
	if status, _ := postContactForm(t, srv, "", contactForm(contactEmail(), "")); status != 429 {
		t.Errorf("sixth request from one client = %d, want 429", status)
	}

	srv = contactServer(t, testLimits(t))
	email := contactEmail()
	for i := range 4 {
		if status, body := postContactForm(t, srv, "", contactForm(email, "")); status != 202 || body != `{"status":"check_email"}` {
			t.Fatalf("request %d = %d %s, want the usual 202", i+1, status, body)
		}
	}
	if n := countContact(t, "email = $1", email); n != 3 {
		t.Errorf("stored %d requests for one address, want 3", n)
	}
}

// TestContactExpiredToken: a link past its 30 minutes, or one that is made up, fails.
func TestContactExpiredToken(t *testing.T) {
	srv := contactServer(t, testLimits(t))
	raw, hash := contact.NewToken()
	email := contactEmail()
	if _, err := pool(t, ownerURL).Exec(context.Background(), `INSERT INTO contact_requests (email, name, topic, message, confirm_token_hash, confirm_expires_at)
		VALUES ($1, 'Late', 'other', 'x', $2, now() - interval '1 minute')`, email, hash); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{raw, "not-a-token", ""} {
		if got := confirmLink(t, srv, tok); got != siteOrigin+"/contact/confirmed?status=expired" {
			t.Errorf("token %q redirects to %q, want the expired page", tok, got)
		}
	}
	if countContact(t, "email = $1 AND state = 'pending'", email) != 1 {
		t.Error("an expired link confirmed the request")
	}
}

func staffContactClient(srv *httptest.Server, p person) adminv1connect.ContactRequestsClient {
	return adminv1connect.NewContactRequestsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

// TestContactStaffInbox: support staff only (API and database), pending
// requests hidden, read, reply by email through Mailpit, close, audit.
func TestContactStaffInbox(t *testing.T) {
	ctx := context.Background()
	owner := pool(t, ownerURL)
	staff := staffServer(t, "mfa")
	sam, ops := newStaff(t, "support-sam"), newStaff(t, "ops-olu")
	for p, role := range map[*person]string{&sam: "support", &ops: "operations"} {
		if _, err := owner.Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	email, pendingEmail := contactEmail(), contactEmail()
	var id uuid.UUID
	if err := owner.QueryRow(ctx, `INSERT INTO contact_requests (email, name, topic, message, state, confirmed_at)
		VALUES ($1, 'Ada', 'support', 'Locked out of sign-up', 'open', now()) RETURNING id`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, "INSERT INTO contact_requests (email, name, topic, message) VALUES ($1, 'Pending', 'other', 'x')", pendingEmail); err != nil {
		t.Fatal(err)
	}

	_, err := staffContactClient(staff, ops).ListContactRequests(ctx, req(&adminv1.ListContactRequestsRequest{}))
	wantCode(t, "operations staff list", err, connect.CodePermissionDenied)
	_, err = staffContactClient(staff, ops).ReplyContactRequest(ctx, req(&adminv1.ReplyContactRequestRequest{RequestId: id.String(), Body: "hi"}))
	wantCode(t, "operations staff reply", err, connect.CodePermissionDenied)
	var denied int
	_ = owner.QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE actor_id = $1 AND action LIKE 'contact.%' AND outcome = 'denied'", ops.ID).Scan(&denied)
	if denied != 2 {
		t.Errorf("%d refusals audited, want 2", denied)
	}
	asStaff := func(p person, q string) (int, error) {
		tx, err := pool(t, adminURL).Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SELECT set_config('app.staff_id', $1, true)", p.ID.String()); err != nil {
			t.Fatal(err)
		}
		var n int
		err = tx.QueryRow(ctx, q).Scan(&n)
		return n, err
	}
	if n, err := asStaff(ops, "SELECT count(*) FROM contact_requests"); err != nil || n != 0 {
		t.Errorf("operations staff read %d requests (%v), want 0", n, err)
	}
	if n, err := asStaff(sam, "SELECT count(*) FROM contact_requests WHERE email = '"+pendingEmail+"'"); err != nil || n != 0 {
		t.Errorf("support staff read %d pending requests (%v), want 0", n, err)
	}
	for _, q := range []string{"SELECT count(confirm_token_hash) FROM contact_requests", "SELECT count(ip_hash) FROM contact_requests"} {
		if _, err := asStaff(sam, q); sqlState(err) != insufficientPrivilege {
			t.Errorf("admin role %q: err = %v, want permission denied", q, err)
		}
	}
	for _, stmt := range []string{"UPDATE contact_requests SET state = 'closed', closed_at = now()", "DELETE FROM contact_requests", "INSERT INTO river.river_job (kind, args) VALUES ('store_execute', '{}')"} {
		if _, err := pool(t, adminURL).Exec(ctx, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("admin role %q: err = %v, want permission denied", stmt, err)
		}
	}

	sc := staffContactClient(staff, sam)
	list, err := sc.ListContactRequests(ctx, req(&adminv1.ListContactRequestsRequest{Search: email[:12], State: "open"}))
	if err != nil || len(list.Msg.GetData().GetRequests()) != 1 || list.Msg.GetData().GetRequests()[0].GetRead() {
		t.Fatalf("support list = %v, %v; want the one unread request", list, err)
	}
	got, err := sc.GetContactRequest(ctx, req(&adminv1.GetContactRequestRequest{RequestId: id.String()}))
	if err != nil || got.Msg.GetData().GetMessage() != "Locked out of sign-up" || !got.Msg.GetData().GetRequest().GetRead() {
		t.Fatalf("get = %v, %v", got, err)
	}
	reply, err := sc.ReplyContactRequest(ctx, req(&adminv1.ReplyContactRequestRequest{RequestId: id.String(), Body: "Try signing up again now."}))
	if err != nil {
		t.Fatal(err)
	}
	replyID := uuid.MustParse(reply.Msg.GetData().GetReplyId())
	var jobs int
	_ = owner.QueryRow(ctx, "SELECT count(*) FROM river.river_job WHERE kind = 'contact_reply_email' AND args->>'reply_id' = $1", replyID.String()).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("%d reply jobs queued, want 1", jobs)
	}
	if countContact(t, "id = $1 AND state = 'answered' AND last_reply_at IS NOT NULL", id) != 1 {
		t.Error("the request is not answered")
	}
	if err := worker.SendContactReply(ctx, pool(t, workerURL), contactMail(t, staff), replyID); err != nil {
		t.Fatal(err)
	}
	text, replyTo := mailpitMessage(t, email)
	if !strings.Contains(text, "Try signing up again now.") || len(replyTo) != 1 || replyTo[0] != "support@patchpilot.localhost" {
		t.Errorf("reply email = %q, Reply-To %v", text, replyTo)
	}
	var sent bool
	_ = owner.QueryRow(ctx, "SELECT sent_at IS NOT NULL FROM contact_replies WHERE id = $1", replyID).Scan(&sent)
	if !sent {
		t.Error("the reply is not marked sent")
	}
	if err := worker.SendContactReply(ctx, pool(t, workerURL), worker.ContactMail{}, replyID); err != nil {
		t.Errorf("a sent reply is sent again: %v", err)
	}

	if _, err := sc.CloseContactRequest(ctx, req(&adminv1.CloseContactRequestRequest{RequestId: id.String()})); err != nil {
		t.Fatal(err)
	}
	_, err = sc.ReplyContactRequest(ctx, req(&adminv1.ReplyContactRequestRequest{RequestId: id.String(), Body: "more"}))
	wantCode(t, "reply to a closed request", err, connect.CodeFailedPrecondition)
	var pendingID string
	_ = owner.QueryRow(ctx, "SELECT id FROM contact_requests WHERE email = $1", pendingEmail).Scan(&pendingID)
	_, err = sc.GetContactRequest(ctx, req(&adminv1.GetContactRequestRequest{RequestId: pendingID}))
	wantCode(t, "get a pending request", err, connect.CodeNotFound)

	var audited int
	_ = owner.QueryRow(ctx, `SELECT count(DISTINCT action) FROM staff.audit_events WHERE actor_id = $1 AND target_id = $2 AND outcome = 'success'
		AND action IN ('contact.view', 'contact.reply', 'contact.close')`, sam.ID, id).Scan(&audited)
	if audited != 3 {
		t.Errorf("%d of view, reply and close audited", audited)
	}
}

// TestContactRetention: pending after 72 hours and closed after 12 months go;
// address hashes are cleared after 30 days; the rest stays.
func TestContactRetention(t *testing.T) {
	ctx := context.Background()
	owner := pool(t, ownerURL)
	old, closed, keep, recent := contactEmail(), contactEmail(), contactEmail(), contactEmail()
	for _, stmt := range []string{
		`INSERT INTO contact_requests (email, name, topic, message, created_at) VALUES ('` + old + `', 'a', 'other', 'x', now() - interval '73 hours')`,
		`INSERT INTO contact_requests (email, name, topic, message, state, confirmed_at, closed_at) VALUES ('` + closed + `', 'a', 'other', 'x', 'closed', now(), now() - interval '13 months')`,
		`INSERT INTO contact_requests (email, name, topic, message, state, confirmed_at, ip_hash, created_at) VALUES ('` + keep + `', 'a', 'other', 'x', 'open', now(), decode(repeat('ab', 32), 'hex'), now() - interval '31 days')`,
		`INSERT INTO contact_requests (email, name, topic, message, ip_hash) VALUES ('` + recent + `', 'a', 'other', 'x', decode(repeat('ab', 32), 'hex'))`,
	} {
		if _, err := owner.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := worker.ContactRetention(ctx, pool(t, workerURL)); err != nil {
		t.Fatal(err)
	}
	if n := countContact(t, "email IN ($1, $2)", old, closed); n != 0 {
		t.Errorf("%d expired requests kept", n)
	}
	if countContact(t, "email = $1 AND ip_hash IS NULL", keep) != 1 || countContact(t, "email = $1 AND ip_hash IS NOT NULL", recent) != 1 {
		t.Error("address hashes were not cleared after 30 days only")
	}
}
