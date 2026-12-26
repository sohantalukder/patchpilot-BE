package notify

import (
	"fmt"
	"html/template"
	"time"
)

var signInCodeHTML = template.Must(template.New("code").Parse(`<h1 style="margin:0 0 12px;font-size:20px;line-height:1.3;font-weight:600;">Your sign-in code</h1>
<p style="margin:0;font-size:15px;line-height:1.6;color:#3f3f46;">Enter this code in PatchPilot to finish signing in. It works once and expires in {{.TTL}}.</p>
<p style="margin:24px 0;padding:16px;background:#f4f4f5;border-radius:10px;text-align:center;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:32px;font-weight:600;letter-spacing:0.35em;color:#09090b;">{{.Code}}</p>
<p style="margin:0;padding-top:16px;border-top:1px solid #f4f4f5;font-size:13px;line-height:1.5;color:#71717a;">Didn't try to sign in? Someone may know your password. Change it in Settings, Account, and don't share this code with anyone; PatchPilot will never ask you for it.</p>`))

func signInCodeBodies(code string, ttl time.Duration) (text, html string, err error) {
	minutes := fmt.Sprintf("%d minutes", int(ttl.Minutes()))
	text = "Your PatchPilot sign-in code is " + code + ".\n\nIt works once and expires in " + minutes +
		".\n\nDidn't try to sign in? Someone may know your password: change it in Settings, Account. PatchPilot will never ask you for this code.\n"
	body, err := render(signInCodeHTML, struct{ Code, TTL string }{code, minutes})
	if err != nil {
		return "", "", err
	}
	html, err = framed("Your PatchPilot sign-in code", body, "You got this email because someone signed in to your PatchPilot account.")
	return text, html, err
}
