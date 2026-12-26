package notify

import (
	"bytes"
	"fmt"
	"html/template"
	"time"
)

// signInCodeHTML is the sign-in code email in PatchPilot's look; inline
// styles only, because mail clients drop <style>.
var signInCodeHTML = template.Must(template.New("code").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light"><title>Your PatchPilot sign-in code</title></head>
<body style="margin:0;padding:0;background:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#09090b;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f4f5;padding:32px 16px;"><tr><td align="center">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;">
<tr><td style="padding:0 4px 20px;"><table role="presentation" cellpadding="0" cellspacing="0"><tr>
<td style="width:32px;height:32px;background:#f2541b;border-radius:8px;text-align:center;vertical-align:middle;color:#ffffff;font-size:18px;font-weight:700;line-height:32px;">&#8963;</td>
<td style="padding-left:10px;font-size:16px;font-weight:600;letter-spacing:-0.01em;">PatchPilot</td></tr></table></td></tr>
<tr><td style="background:#ffffff;border:1px solid #e4e4e7;border-radius:12px;padding:32px 28px;">
<h1 style="margin:0 0 12px;font-size:20px;line-height:1.3;font-weight:600;">Your sign-in code</h1>
<p style="margin:0;font-size:15px;line-height:1.6;color:#3f3f46;">Enter this code in PatchPilot to finish signing in. It works once and expires in {{.TTL}}.</p>
<p style="margin:24px 0;padding:16px;background:#f4f4f5;border-radius:10px;text-align:center;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:32px;font-weight:600;letter-spacing:0.35em;color:#09090b;">{{.Code}}</p>
<p style="margin:0;padding-top:16px;border-top:1px solid #f4f4f5;font-size:13px;line-height:1.5;color:#71717a;">Didn't try to sign in? Someone may know your password. Change it in Settings, Account, and don't share this code with anyone; PatchPilot will never ask you for it.</p>
</td></tr>
<tr><td style="padding:20px 4px 0;font-size:12px;line-height:1.5;color:#a1a1aa;">PatchPilot ships signed over-the-air updates for React Native apps, with rollouts you control.<br>You got this email because someone signed in to your PatchPilot account.</td></tr>
</table></td></tr></table></body></html>`))

func signInCodeBodies(code string, ttl time.Duration) (text, html string, err error) {
	minutes := fmt.Sprintf("%d minutes", int(ttl.Minutes()))
	text = "Your PatchPilot sign-in code is " + code + ".\n\nIt works once and expires in " + minutes +
		".\n\nDidn't try to sign in? Someone may know your password: change it in Settings, Account. PatchPilot will never ask you for this code.\n"
	var b bytes.Buffer
	if err := signInCodeHTML.Execute(&b, struct{ Code, TTL string }{code, minutes}); err != nil {
		return "", "", err
	}
	return text, b.String(), nil
}
