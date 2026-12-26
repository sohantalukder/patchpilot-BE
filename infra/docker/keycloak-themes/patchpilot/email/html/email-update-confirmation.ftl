<#import "template.ftl" as layout>
<@layout.emailLayout title=msg("ppEmailChangeTitle") button=msg("ppEmailChangeButton") link=link note=msg("ppEmailChangeNote")>
<p style="margin:0;">${msg("ppEmailChangeBody", newEmail, linkExpirationFormatter(linkExpiration))}</p>
</@layout.emailLayout>
