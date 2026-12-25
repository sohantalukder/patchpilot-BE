//go:build integration

package integration

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

func ticketsClient(srv *httptest.Server, p person) customerv1connect.TicketsClient {
	return customerv1connect.NewTicketsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

func staffTicketsClient(srv *httptest.Server, p person) adminv1connect.TicketsClient {
	return adminv1connect.NewTicketsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

// download fetches a presigned link and returns the body and Content-Disposition.
func download(t *testing.T, url string) ([]byte, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("GET attachment = %d %s", res.StatusCode, b)
	}
	return b, res.Header.Get("Content-Disposition")
}

// TestSupportTickets checks ADR-0023 end to end: who sees which tickets,
// attachment limits and the worker's check, download links, the support-only
// staff inbox enforced by the database, a grant asked for from a ticket, both
// audit logs and the logged emails.
func TestSupportTickets(t *testing.T) {
	ctx := context.Background()
	srv, staff := customerServer(t), staffServer(t, "mfa")
	startWorker(t)
	owner, admin, dev, outsider := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "dev"), newCustomer(t, "outsider")
	org := newOrgFor(t, orgClient(srv, owner), "Ticket org").GetId()
	otherOrg := newOrgFor(t, orgClient(srv, outsider), "Other org").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	sam, ops := newStaff(t, "support-sam"), newStaff(t, "ops-olu")
	for p, role := range map[*person]string{&sam: "support", &ops: "operations"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}

	// Members open tickets; each sees their own, owners and admins see all.
	_, err := ticketsClient(srv, dev).CreateTicket(ctx, req(&customerv1.CreateTicketRequest{OrganizationId: org, Subject: "hi", Body: "x"}))
	wantCode(t, "two-character subject", err, connect.CodeInvalidArgument)
	devSubject := "Rollout stuck " + randomSuffix()
	created, err := ticketsClient(srv, dev).CreateTicket(ctx, req(&customerv1.CreateTicketRequest{OrganizationId: org, Subject: devSubject, Body: "Our Android rollout paused at 10%."}))
	if err != nil || created.Msg.GetData().GetNumber() != 1 {
		t.Fatalf("developer's ticket = %v, %v", created, err)
	}
	devMsg := created.Msg.GetData().GetMessageId()
	ownerTicket, err := ticketsClient(srv, owner).CreateTicket(ctx, req(&customerv1.CreateTicketRequest{OrganizationId: org, Subject: "Billing question", Body: "Which plan fits us?"}))
	if err != nil || ownerTicket.Msg.GetData().GetNumber() != 2 {
		t.Fatalf("owner's ticket = %v, %v", ownerTicket, err)
	}
	count := func(p person) int {
		res, err := ticketsClient(srv, p).ListTickets(ctx, req(&customerv1.ListTicketsRequest{OrganizationId: org}))
		if err != nil {
			t.Fatalf("list tickets: %v", err)
		}
		return len(res.Msg.GetData().GetTickets())
	}
	if d, o, a := count(dev), count(owner), count(admin); d != 1 || o != 2 || a != 2 {
		t.Fatalf("tickets seen: developer %d, owner %d, admin %d; want 1, 2, 2", d, o, a)
	}
	get := func(p person, orgID string, n int32) (*customerv1.Ticket, error) {
		res, err := ticketsClient(srv, p).GetTicket(ctx, req(&customerv1.GetTicketRequest{OrganizationId: orgID, Number: n}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetTicket(), nil
	}
	_, err = get(dev, org, 2)
	wantCode(t, "developer reading the owner's ticket", err, connect.CodeNotFound)
	_, err = get(outsider, org, 1)
	wantCode(t, "another organization's ticket", err, connect.CodeNotFound)
	_, err = get(outsider, otherOrg, 1)
	wantCode(t, "a ticket number the other organization doesn't have", err, connect.CodeNotFound)
	if _, err := get(owner, org, 1); err != nil {
		t.Fatalf("owner reading the developer's ticket: %v", err)
	}

	// Attachments: declared limits, then the worker's check.
	attach := func(p person, msg, name, ctype string, data []byte, size int64) (*customerv1.CreateAttachmentUploadData, error) {
		res, err := ticketsClient(srv, p).CreateAttachmentUpload(ctx, req(&customerv1.CreateAttachmentUploadRequest{OrganizationId: org, Number: 1,
			MessageId: msg, FileName: name, ContentType: ctype, Sha256: sha256Hex(data), SizeBytes: size}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData(), nil
	}
	send := func(d *customerv1.CreateAttachmentUploadData, data []byte) string {
		r, err := http.NewRequest(http.MethodPut, d.GetUpload().GetUrl(), bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("PUT = %v, %v", res, err)
		}
		res.Body.Close()
		id := d.GetAttachment().GetId()
		if _, err := ticketsClient(srv, dev).CompleteAttachment(ctx, req(&customerv1.CompleteAttachmentRequest{OrganizationId: org, Number: 1, AttachmentId: id})); err != nil {
			t.Fatalf("complete: %v", err)
		}
		return id
	}
	png := []byte("\x89PNG\r\n\x1a\n a screenshot")
	_, err = attach(dev, devMsg, "tool.exe", "application/x-msdownload", png, int64(len(png)))
	wantCode(t, "executable type", err, connect.CodeInvalidArgument)
	_, err = attach(dev, devMsg, "huge.png", "image/png", png, 10<<20+1)
	wantCode(t, "over 10 MiB", err, connect.CodeInvalidArgument)
	_, err = attach(owner, devMsg, "shot.png", "image/png", png, int64(len(png)))
	wantCode(t, "attaching to someone else's message", err, connect.CodeNotFound)
	up, err := attach(dev, devMsg, "shot.png", "image/png", png, int64(len(png)))
	if err != nil || up.GetAttachment().GetState() != "pending" {
		t.Fatalf("declare PNG = %v, %v", up, err)
	}
	good := send(up, png)
	fake := []byte("MZ\x90\x00 this is a Windows program")
	up, err = attach(dev, devMsg, "fake.png", "image/png", fake, int64(len(fake)))
	if err != nil {
		t.Fatal(err)
	}
	bad := send(up, fake)

	states := func() map[string]*customerv1.TicketAttachment {
		tk, err := get(dev, org, 1)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*customerv1.TicketAttachment{}
		for _, a := range tk.GetMessages()[0].GetAttachments() {
			out[a.GetId()] = a
		}
		return out
	}
	deadline := time.Now().Add(30 * time.Second)
	for s := states(); s[good].GetState() == "pending" || s[bad].GetState() == "pending"; s = states() {
		if time.Now().After(deadline) {
			t.Fatalf("attachments still pending: %v", s)
		}
		time.Sleep(200 * time.Millisecond)
	}
	s := states()
	if s[good].GetState() != "ready" || s[bad].GetState() != "rejected" || !strings.Contains(s[bad].GetRejectReason(), "not image/png") {
		t.Fatalf("after the check: good %v, fake %v", s[good], s[bad])
	}
	for i := 0; i < 4; i++ { // the rejected file doesn't count: 1 ready + 4 pending = 5
		if _, err := attach(dev, devMsg, "log.txt", "text/plain", []byte("line"), 4); err != nil {
			t.Fatalf("attachment %d: %v", i+2, err)
		}
	}
	_, err = attach(dev, devMsg, "sixth.txt", "text/plain", []byte("line"), 4)
	wantCode(t, "sixth file on one message", err, connect.CodeAborted)

	// Download links: only members who see the ticket, only checked files.
	link := func(p person, orgID, id string) (string, error) {
		res, err := ticketsClient(srv, p).GetAttachmentLink(ctx, req(&customerv1.GetAttachmentLinkRequest{OrganizationId: orgID, Number: 1, AttachmentId: id}))
		if err != nil {
			return "", err
		}
		return res.Msg.GetData().GetUrl(), nil
	}
	url, err := link(dev, org, good)
	if err != nil {
		t.Fatalf("developer's link: %v", err)
	}
	if body, disp := download(t, url); !bytes.Equal(body, png) || !strings.HasPrefix(disp, "attachment") {
		t.Fatalf("download = %q, disposition %q", body, disp)
	}
	if _, err := link(owner, org, good); err != nil {
		t.Fatalf("owner's link: %v", err)
	}
	_, err = link(outsider, org, good)
	wantCode(t, "outsider's link", err, connect.CodeNotFound)
	_, err = link(outsider, otherOrg, good)
	wantCode(t, "link through another organization", err, connect.CodeNotFound)
	_, err = link(dev, org, bad)
	wantCode(t, "link to a rejected file", err, connect.CodeNotFound)

	// customer-api's and admin-api's storage identities read only tickets/ in the verified bucket.
	for _, id := range []string{"pp-customer-api", "pp-admin-api"} {
		_, err := rawS3(t, id).GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String("pp-verified"), Key: aws.String("org/" + org + "/sha256/" + sha256Hex(png))})
		if err == nil || !strings.Contains(err.Error(), "AccessDenied") {
			t.Errorf("%s reading outside tickets/: %v, want AccessDenied", id, err)
		}
		if _, err := rawS3(t, id).PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String("pp-verified"), Key: aws.String("tickets/" + org + "/x"), Body: strings.NewReader("x")}); err == nil {
			t.Errorf("%s wrote to tickets/", id)
		}
	}

	// Staff: support role only, and the database agrees.
	_, err = staffTicketsClient(staff, ops).ListTickets(ctx, req(&adminv1.ListTicketsRequest{}))
	wantCode(t, "operations reading tickets", err, connect.CodePermissionDenied)
	inbox, err := staffTicketsClient(staff, sam).ListTickets(ctx, req(&adminv1.ListTicketsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var ticketID string
	for _, tk := range inbox.Msg.GetData().GetTickets() {
		if tk.GetOrganizationId() == org && tk.GetNumber() == 1 {
			ticketID = tk.GetId()
			if tk.GetOrganizationName() != "Ticket org" || tk.GetSubject() != devSubject {
				t.Fatalf("inbox row = %v", tk)
			}
		}
	}
	if ticketID == "" {
		t.Fatal("the developer's ticket is not in the support inbox")
	}
	_, err = staffTicketsClient(staff, ops).GetTicket(ctx, req(&adminv1.GetTicketRequest{TicketId: ticketID}))
	wantCode(t, "operations reading a ticket", err, connect.CodePermissionDenied)
	thread, err := staffTicketsClient(staff, sam).GetTicket(ctx, req(&adminv1.GetTicketRequest{TicketId: ticketID}))
	if err != nil || len(thread.Msg.GetData().GetMessages()) != 1 {
		t.Fatalf("staff thread = %v, %v", thread, err)
	}
	if raw := thread.Msg.String(); strings.Contains(raw, dev.ID.String()) || strings.Contains(raw, dev.Email) {
		t.Fatalf("the staff thread shows the customer's identity: %s", raw)
	}
	staffDB(t, sam, ops)

	_, err = staffTicketsClient(staff, sam).ReplyTicket(ctx, req(&adminv1.ReplyTicketRequest{TicketId: ticketID, Body: ""}))
	wantCode(t, "empty staff reply", err, connect.CodeInvalidArgument)
	if _, err := staffTicketsClient(staff, sam).ReplyTicket(ctx, req(&adminv1.ReplyTicketRequest{TicketId: ticketID, Body: "We are looking at the pause now."})); err != nil {
		t.Fatalf("staff reply: %v", err)
	}
	list, err := ticketsClient(srv, dev).ListTickets(ctx, req(&customerv1.ListTicketsRequest{OrganizationId: org}))
	if err != nil || list.Msg.GetData().GetTickets()[0].GetUnread() != 1 || list.Msg.GetData().GetTickets()[0].GetStatus() != "waiting_on_customer" {
		t.Fatalf("after a staff reply = %v, %v; want 1 unread, waiting on customer", list, err)
	}
	tk, err := get(dev, org, 1)
	if err != nil || tk.GetMessages()[1].GetAuthorType() != "staff" || tk.GetMessages()[1].GetMine() || !tk.GetMessages()[0].GetMine() {
		t.Fatalf("thread after the reply = %v, %v", tk, err)
	}
	if list, _ := ticketsClient(srv, dev).ListTickets(ctx, req(&customerv1.ListTicketsRequest{OrganizationId: org})); list.Msg.GetData().GetTickets()[0].GetUnread() != 0 {
		t.Fatal("opening the ticket left the reply unread")
	}
	if _, err := staffTicketsClient(staff, sam).SetTicketStatus(ctx, req(&adminv1.SetTicketStatusRequest{TicketId: ticketID, Status: "resolved"})); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	_, err = staffTicketsClient(staff, sam).SetTicketStatus(ctx, req(&adminv1.SetTicketStatusRequest{TicketId: ticketID, Status: "closed"}))
	wantCode(t, "unknown status", err, connect.CodeInvalidArgument)
	if _, err := ticketsClient(srv, dev).ReplyTicket(ctx, req(&customerv1.ReplyTicketRequest{OrganizationId: org, Number: 1, Body: "It paused again."})); err != nil {
		t.Fatalf("customer reply: %v", err)
	}
	if tk, _ := get(dev, org, 1); tk.GetSummary().GetStatus() != "waiting_on_support" {
		t.Fatalf("a reply to a resolved ticket left it %s", tk.GetSummary().GetStatus())
	}
	_, err = staffTicketsClient(staff, sam).AssignTicket(ctx, req(&adminv1.AssignTicketRequest{TicketId: ticketID, AssigneeId: ops.ID.String()}))
	wantCode(t, "assigning to non-support staff", err, connect.CodeInvalidArgument)
	if _, err := staffTicketsClient(staff, sam).AssignTicket(ctx, req(&adminv1.AssignTicketRequest{TicketId: ticketID, AssigneeId: sam.ID.String()})); err != nil {
		t.Fatalf("assign: %v", err)
	}
	mine, err := staffTicketsClient(staff, sam).ListTickets(ctx, req(&adminv1.ListTicketsRequest{Assignee: "me", Status: "waiting_on_support"}))
	if err != nil || len(mine.Msg.GetData().GetTickets()) != 1 || mine.Msg.GetData().GetTickets()[0].GetId() != ticketID {
		t.Fatalf("assigned to me = %v, %v", mine, err)
	}

	staffLink := func(id string) (string, error) {
		res, err := staffTicketsClient(staff, sam).GetAttachmentLink(ctx, req(&adminv1.GetAttachmentLinkRequest{TicketId: ticketID, AttachmentId: id}))
		if err != nil {
			return "", err
		}
		return res.Msg.GetData().GetUrl(), nil
	}
	url, err = staffLink(good)
	if err != nil {
		t.Fatalf("staff link: %v", err)
	}
	if body, _ := download(t, url); !bytes.Equal(body, png) {
		t.Fatalf("staff download = %q", body)
	}
	_, err = staffLink(bad)
	wantCode(t, "staff link to a rejected file", err, connect.CodeNotFound)
	_, err = staffTicketsClient(staff, ops).GetAttachmentLink(ctx, req(&adminv1.GetAttachmentLinkRequest{TicketId: ticketID, AttachmentId: good}))
	wantCode(t, "operations' link", err, connect.CodePermissionDenied)

	// Access asked for from the ticket is the ADR-0020 grant, linked to the ticket.
	asked, err := staffTicketsClient(staff, sam).RequestTicketAccess(ctx, req(&adminv1.RequestTicketAccessRequest{TicketId: ticketID}))
	if err != nil || asked.Msg.GetData().GetGrant().GetPurpose() != "Ticket #1: "+devSubject {
		t.Fatalf("request access = %v, %v", asked, err)
	}
	_, err = staffTicketsClient(staff, sam).RequestTicketAccess(ctx, req(&adminv1.RequestTicketAccessRequest{TicketId: ticketID}))
	wantCode(t, "asking twice", err, connect.CodeAlreadyExists)
	tk, err = get(dev, org, 1)
	if err != nil || len(tk.GetAccessRequests()) != 1 || tk.GetAccessRequests()[0].GetStatus() != "requested" {
		t.Fatalf("the ticket's access requests = %v, %v", tk.GetAccessRequests(), err)
	}
	grantID := tk.GetAccessRequests()[0].GetId()
	if _, err := supportClient(srv, owner).ApproveGrant(ctx, req(&customerv1.ApproveGrantRequest{OrganizationId: org, GrantId: grantID, Hours: 2})); err != nil {
		t.Fatalf("owner approving from the ticket: %v", err)
	}
	if _, err := staffSupportClient(staff, sam).GetSupportView(ctx, req(&adminv1.GetSupportViewRequest{OrganizationId: org})); err != nil {
		t.Fatalf("support view under the ticket's grant: %v", err)
	}
	var linked int
	if err := db.InTenantTx(ctx, pool(t, customerURL), uuid.MustParse(org), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM support_grants WHERE id = $1 AND ticket_id = $2", grantID, ticketID).Scan(&linked)
	}); err != nil || linked != 1 {
		t.Fatalf("grant linked to the ticket: %d rows, %v", linked, err)
	}

	// Both audit logs.
	for action, want := range map[string]int{"ticket.create": 2, "ticket.staff_reply": 1, "ticket.status": 1, "ticket.attachment_ready": 1,
		"ticket.attachment_reject": 1, "ticket.attachment_download": 3, "support.approve": 1} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = $1 AND outcome IN ('success', 'failure')", action); n != want {
			t.Errorf("organization audit %s = %d, want %d", action, n, want)
		}
	}
	for _, c := range []struct {
		who            person
		action, result string
		min            int
	}{
		{ops, "ticket.list", "denied", 1}, {ops, "ticket.view", "denied", 1}, {ops, "ticket.attachment_download", "denied", 1},
		{sam, "ticket.view", "success", 1}, {sam, "ticket.reply", "success", 1}, {sam, "ticket.status", "success", 1},
		{sam, "ticket.assign", "success", 1}, {sam, "ticket.attachment_download", "success", 1}, {sam, "support.request", "success", 1},
	} {
		var n int
		if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE actor_id = $1 AND action = $2 AND outcome = $3", c.who.ID, c.action, c.result).Scan(&n); err != nil || n < c.min {
			t.Errorf("staff audit %s %s = %d %v", c.action, c.result, n, err)
		}
	}

	// Emails are logged, not sent, and reach ops.app_logs.
	for _, to := range []string{"support", "ticket-creator:" + ticketID, "org-owners:" + org} {
		deadline := time.Now().Add(10 * time.Second)
		for {
			var n int
			if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM ops.app_logs WHERE message LIKE 'email not sent%' AND attrs->>'email_to' = $1", to).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("no logged email to %s", to)
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
}

// staffDB checks the database itself as admin-api: ticket rows only for the
// support role, listed columns only, no direct writes, nothing else of the
// organization without a grant.
func staffDB(t *testing.T, support, other person) {
	t.Helper()
	ctx := context.Background()
	rows := func(p person, query string) (int, error) {
		tx, err := pool(t, adminURL).Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SELECT set_config('app.staff_id', $1, true)", p.ID.String()); err != nil {
			t.Fatal(err)
		}
		var n int
		err = tx.QueryRow(ctx, query).Scan(&n)
		return n, err
	}
	if n, err := rows(other, "SELECT count(*) FROM tickets"); err != nil || n != 0 {
		t.Errorf("operations staff see %d tickets (%v), want 0", n, err)
	}
	if n, err := rows(support, "SELECT count(*) FROM tickets"); err != nil || n == 0 {
		t.Errorf("support staff see %d tickets (%v)", n, err)
	}
	if n, err := rows(support, "SELECT count(*) FROM apps"); err != nil || n != 0 {
		t.Errorf("support staff without a grant see %d apps (%v), want 0", n, err)
	}
	for _, q := range []string{
		"SELECT count(created_by) FROM tickets",
		"SELECT count(author_id) FROM ticket_messages",
		"SELECT count(sha256) FROM ticket_attachments",
		"SELECT count(*) FROM ticket_reads",
	} {
		if _, err := rows(support, q); sqlState(err) != insufficientPrivilege {
			t.Errorf("admin role %q: err = %v, want permission denied", q, err)
		}
	}
	for _, stmt := range []string{
		"UPDATE tickets SET status = 'resolved'",
		"INSERT INTO ticket_messages (org_id, ticket_id, author_type, author_id, author_name, body) SELECT org_id, id, 'staff', id, 'x', 'x' FROM tickets LIMIT 1",
		"UPDATE ticket_attachments SET state = 'ready'",
	} {
		if _, err := pool(t, adminURL).Exec(ctx, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("admin role %q: err = %v, want permission denied", stmt, err)
		}
	}
	for _, env := range []string{deliveryURL, workerURL} {
		for _, table := range []string{"tickets", "ticket_messages", "ticket_reads"} {
			if _, err := pool(t, env).Exec(ctx, "SELECT * FROM "+table+" LIMIT 1"); sqlState(err) != insufficientPrivilege {
				t.Errorf("%s reading %s: err = %v, want permission denied", env, table, err)
			}
		}
	}
}
