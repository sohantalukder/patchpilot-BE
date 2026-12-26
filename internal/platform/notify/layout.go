package notify

import (
	"bytes"
	"html/template"
)

// layout is every PatchPilot email's frame: logo, a white card holding the
// message, and a footer saying why it was sent. Inline styles only, because
// mail clients drop <style>.
var layout = template.Must(template.New("layout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light"><title>{{.Title}}</title></head>
<body style="margin:0;padding:0;background:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#09090b;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f4f5;padding:32px 16px;"><tr><td align="center">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;">
<tr><td style="padding:0 4px 20px;"><table role="presentation" cellpadding="0" cellspacing="0"><tr>
<td style="width:32px;height:32px;background:#f2541b;border-radius:8px;text-align:center;vertical-align:middle;color:#ffffff;font-size:18px;font-weight:700;line-height:32px;">&#8963;</td>
<td style="padding-left:10px;font-size:16px;font-weight:600;letter-spacing:-0.01em;">PatchPilot</td></tr></table></td></tr>
<tr><td style="background:#ffffff;border:1px solid #e4e4e7;border-radius:12px;padding:32px 28px;">
{{.Body}}
</td></tr>
<tr><td style="padding:20px 4px 0;font-size:12px;line-height:1.5;color:#a1a1aa;">PatchPilot ships signed over-the-air updates for React Native apps, with rollouts you control.<br>{{.Footer}}</td></tr>
</table></td></tr></table></body></html>`))

// framed puts body, already escaped by its own template, in the layout.
func framed(title string, body template.HTML, footer template.HTML) (string, error) {
	var b bytes.Buffer
	err := layout.Execute(&b, struct {
		Title        string
		Body, Footer template.HTML
	}{title, body, footer})
	return b.String(), err
}

// render runs t with data into HTML safe to frame.
func render(t *template.Template, data any) (template.HTML, error) {
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return template.HTML(b.String()), nil // #nosec G203 -- t is an html/template, so its output is escaped
}
