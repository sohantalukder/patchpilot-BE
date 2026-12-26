<#import "template.ftl" as layout>
<@layout.emailLayout title=msg("ppResetTitle") button=msg("ppResetButton") link=link note=msg("ppResetNote")>
<p style="margin:0;">${msg("ppResetBody", linkExpirationFormatter(linkExpiration))}</p>
</@layout.emailLayout>
