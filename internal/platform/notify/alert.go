package notify

import (
	"context"
	"html/template"
	"strings"
)

// Alert is one alert email (ADR-0026 amendment): what happened in which
// organization, the facts as label and value rows, and links to see it and
// to change which alerts the person gets.
type Alert struct {
	Org       string
	Subject   string
	Heading   string
	Summary   string
	Details   [][2]string
	Link      string // the page to see it
	LinkLabel string
	Manage    string // the person's notification settings
}

var alertHTML = template.Must(template.New("alert").Parse(`<p style="margin:0 0 6px;font-size:13px;font-weight:500;color:#71717a;">{{.Org}}</p>
<h1 style="margin:0 0 12px;font-size:20px;line-height:1.3;font-weight:600;">{{.Heading}}</h1>
<p style="margin:0;font-size:15px;line-height:1.6;color:#3f3f46;">{{.Summary}}</p>
{{if .Details}}<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="margin:20px 0 0;border-top:1px solid #f4f4f5;font-size:14px;line-height:1.5;">
{{range .Details}}<tr><td style="padding:8px 12px 8px 0;border-bottom:1px solid #f4f4f5;color:#71717a;white-space:nowrap;vertical-align:top;">{{index . 0}}</td><td style="padding:8px 0;border-bottom:1px solid #f4f4f5;color:#09090b;">{{index . 1}}</td></tr>
{{end}}</table>{{end}}
{{if .Link}}<p style="margin:24px 0 0;"><a href="{{.Link}}" style="display:inline-block;background:#09090b;color:#ffffff;text-decoration:none;font-size:14px;font-weight:500;padding:10px 16px;border-radius:8px;">{{.LinkLabel}}</a></p>{{end}}`))

var alertFooter = template.Must(template.New("footer").Parse(`You got this email because you turned it on in your notification settings for {{.Org}}. <a href="{{.Manage}}" style="color:#71717a;">Change which emails you get</a>.`))

func alertBodies(a Alert) (text, html string, err error) {
	var t strings.Builder
	t.WriteString(a.Org + "\n\n" + a.Heading + "\n\n" + a.Summary + "\n\n")
	for _, d := range a.Details {
		t.WriteString(d[0] + ": " + d[1] + "\n")
	}
	if a.Link != "" {
		t.WriteString("\n" + a.LinkLabel + ": " + a.Link + "\n")
	}
	t.WriteString("\nYou got this email because you turned it on in your notification settings for " + a.Org + ". Change which emails you get: " + a.Manage + "\n")
	body, err := render(alertHTML, a)
	if err != nil {
		return "", "", err
	}
	footer, err := render(alertFooter, a)
	if err != nil {
		return "", "", err
	}
	html, err = framed(a.Subject, body, footer)
	return t.String(), html, err
}

// SendAlert emails one alert.
func (m *SMTP) SendAlert(ctx context.Context, to string, a Alert) error {
	text, html, err := alertBodies(a)
	if err != nil {
		return err
	}
	return m.Send(ctx, to, a.Subject, text, html)
}
