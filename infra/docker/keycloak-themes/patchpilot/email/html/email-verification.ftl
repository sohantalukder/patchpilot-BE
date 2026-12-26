<#import "template.ftl" as layout>
<@layout.emailLayout title=msg("ppVerifyTitle") button=msg("ppVerifyButton") link=link note=msg("ppVerifyNote")>
<p style="margin:0;">${msg("ppVerifyBody", linkExpirationFormatter(linkExpiration))}</p>
</@layout.emailLayout>
