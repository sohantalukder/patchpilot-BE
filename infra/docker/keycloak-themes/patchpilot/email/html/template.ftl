<#-- Shared layout: brand header, one card, footer. Inline styles only (email clients ignore <style>). -->
<#macro emailLayout title="" button="" link="" note="">
<!doctype html>
<html lang="${locale.language}" dir="${(ltr)?then('ltr','rtl')}">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light"><title>${title}</title></head>
<body style="margin:0;padding:0;background:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#09090b;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f4f5;padding:32px 16px;">
<tr><td align="center">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;">
    <tr><td style="padding:0 4px 20px;">
      <table role="presentation" cellpadding="0" cellspacing="0"><tr>
        <td style="width:32px;height:32px;background:#f2541b;border-radius:8px;text-align:center;vertical-align:middle;color:#ffffff;font-size:18px;font-weight:700;line-height:32px;">&#8963;</td>
        <td style="padding-left:10px;font-size:16px;font-weight:600;letter-spacing:-0.01em;">PatchPilot</td>
      </tr></table>
    </td></tr>
    <tr><td style="background:#ffffff;border:1px solid #e4e4e7;border-radius:12px;padding:32px 28px;">
      <h1 style="margin:0 0 12px;font-size:20px;line-height:1.3;font-weight:600;letter-spacing:-0.01em;">${title}</h1>
      <div style="font-size:15px;line-height:1.6;color:#3f3f46;"><#nested></div>
      <#if link?has_content>
      <table role="presentation" cellpadding="0" cellspacing="0" style="margin:24px 0 8px;"><tr><td style="border-radius:8px;background:#18181b;">
        <a href="${link}" style="display:inline-block;padding:12px 20px;font-size:15px;font-weight:600;color:#ffffff;text-decoration:none;border-radius:8px;">${button}</a>
      </td></tr></table>
      <p style="margin:16px 0 0;font-size:12px;line-height:1.5;color:#71717a;">If the button doesn't work, paste this link into your browser:<br><a href="${link}" style="color:#71717a;word-break:break-all;">${link}</a></p>
      </#if>
      <#if note?has_content><p style="margin:20px 0 0;padding-top:16px;border-top:1px solid #f4f4f5;font-size:13px;line-height:1.5;color:#71717a;">${note}</p></#if>
    </td></tr>
    <tr><td style="padding:20px 4px 0;font-size:12px;line-height:1.5;color:#a1a1aa;">
      PatchPilot ships signed over-the-air updates for React Native apps, with rollouts you control.<br>
      You got this email because of an action on your PatchPilot account.
    </td></tr>
  </table>
</td></tr>
</table>
</body>
</html>
</#macro>
