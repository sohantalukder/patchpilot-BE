package notify

import (
	"context"
	"fmt"
	"html/template"
	"time"
)

var contactConfirmHTML = template.Must(template.New("confirm").Parse(`<h1 style="margin:0 0 12px;font-size:20px;line-height:1.3;font-weight:600;">Confirm your message</h1>
<p style="margin:0;font-size:15px;line-height:1.6;color:#3f3f46;">Hi {{.Name}}, you sent PatchPilot a message from our contact form. Confirm this is your address and we'll read it. The link works once and expires in {{.TTL}}.</p>
<p style="margin:24px 0 0;"><a href="{{.Link}}" style="display:inline-block;background:#09090b;color:#ffffff;text-decoration:none;font-size:14px;font-weight:500;padding:10px 16px;border-radius:8px;">Confirm my message</a></p>
<p style="margin:24px 0 0;padding-top:16px;border-top:1px solid #f4f4f5;font-size:13px;line-height:1.5;color:#71717a;">Didn't write to us? Ignore this email. We delete unconfirmed messages after 3 days.</p>`))

var contactReplyHTML = template.Must(template.New("reply").Parse(`<h1 style="margin:0 0 12px;font-size:20px;line-height:1.3;font-weight:600;">PatchPilot replied to your message</h1>
<p style="margin:0 0 16px;font-size:15px;line-height:1.6;color:#3f3f46;">Hi {{.Name}},</p>
<p style="margin:0;font-size:15px;line-height:1.6;color:#09090b;white-space:pre-wrap;">{{.Body}}</p>
{{if .CanReply}}<p style="margin:24px 0 0;padding-top:16px;border-top:1px solid #f4f4f5;font-size:13px;line-height:1.5;color:#71717a;">Reply to this email to answer.</p>{{end}}`))

// contactConfirmBodies is the confirmation email. It never echoes the message.
func contactConfirmBodies(name, link string, ttl time.Duration) (text, html string, err error) {
	minutes := fmt.Sprintf("%d minutes", int(ttl.Minutes()))
	text = "Hi " + name + ",\n\nYou sent PatchPilot a message from our contact form. Confirm this is your address and we'll read it:\n\n" +
		link + "\n\nThe link works once and expires in " + minutes + ".\n\nDidn't write to us? Ignore this email. We delete unconfirmed messages after 3 days.\n"
	body, err := render(contactConfirmHTML, struct{ Name, Link, TTL string }{name, link, minutes})
	if err != nil {
		return "", "", err
	}
	html, err = framed("Confirm your message to PatchPilot", body, "You got this email because someone entered this address in the PatchPilot contact form.")
	return text, html, err
}

// contactReplyBodies is a staff reply to a contact request. canReply says
// whether answers reach a person (a Reply-To is set).
func contactReplyBodies(name, reply string, canReply bool) (text, html string, err error) {
	text = "Hi " + name + ",\n\n" + reply + "\n"
	if canReply {
		text += "\nReply to this email to answer.\n"
	}
	body, err := render(contactReplyHTML, struct {
		Name, Body string
		CanReply   bool
	}{name, reply, canReply})
	if err != nil {
		return "", "", err
	}
	html, err = framed("PatchPilot replied to your message", body, "You got this email because you wrote to PatchPilot from our contact form.")
	return text, html, err
}

// SendContactConfirm emails the link that confirms a contact request.
func (m *SMTP) SendContactConfirm(ctx context.Context, to, name, link string, ttl time.Duration) error {
	text, html, err := contactConfirmBodies(name, link, ttl)
	if err != nil {
		return err
	}
	return m.Send(ctx, to, "Confirm your message to PatchPilot", text, html)
}

// SendContactReply emails a staff reply; replyTo (may be empty) gets the answer.
func (m *SMTP) SendContactReply(ctx context.Context, to, replyTo, name, reply string) error {
	text, html, err := contactReplyBodies(name, reply, replyTo != "")
	if err != nil {
		return err
	}
	return m.send(ctx, to, replyTo, "PatchPilot replied to your message", text, html)
}
