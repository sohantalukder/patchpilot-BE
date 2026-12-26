<#-- PatchPilot authenticator setup (local Keycloak, development only). Same fields and
     actions as keycloak.v2's login-config-totp.ftl, laid out as three numbered steps. -->
<#import "template.ftl" as layout>
<#import "field.ftl" as field>
<#import "buttons.ftl" as buttons>
<#import "password-commons.ftl" as passwordCommons>
<#import "qr-code.ftl" as qr>
<#-- Keycloak's own "you need to set up an authenticator" notice repeats the page title in red; real errors still show. -->
<#assign setupNotice = message?? && message.summary == msg("configureTotpMessage")>
<@layout.registrationLayout displayRequiredFields=false displayMessage=!messagesPerField.existsError('totp','userLabel') && !setupNotice; section>
    <#if section = "header">
        ${msg("loginTotpTitle")}
    <#elseif section = "form">
        <p class="pp-lede">${msg("ppTotpLede")}</p>

        <ol class="pp-steps" id="kc-totp-settings">
            <li class="pp-step">
                <span class="pp-step-num" aria-hidden="true">1</span>
                <div class="pp-step-body">
                    <h2 class="pp-step-title">${msg("ppTotpStep1Title")}</h2>
                    <p class="pp-step-text">${msg("ppTotpStep1Text")}</p>
                    <ul class="pp-apps" id="kc-totp-supported-apps">
                        <#list totp.supportedApplications as app>
                            <li>${msg(app)}</li>
                        </#list>
                    </ul>
                </div>
            </li>

            <li class="pp-step">
                <span class="pp-step-num" aria-hidden="true">2</span>
                <div class="pp-step-body">
                    <#if mode?? && mode = "manual">
                        <h2 class="pp-step-title">${msg("ppTotpStep2ManualTitle")}</h2>
                        <p class="pp-step-text">${msg("ppTotpStep2ManualText")}</p>
                        <p class="pp-secret" id="kc-totp-secret-key">${totp.totpSecretEncoded}</p>
                        <p class="pp-step-text pp-small">
                            ${msg("loginTotpType")}: ${msg("loginTotp." + totp.policy.type)} ·
                            ${msg("loginTotpAlgorithm")}: ${totp.policy.getAlgorithmKey()} ·
                            ${msg("loginTotpDigits")}: ${totp.policy.digits}<#if totp.policy.type = "totp"> · ${msg("loginTotpInterval")}: ${totp.policy.period}s</#if>
                        </p>
                        <a class="pp-link" href="${totp.qrUrl}" id="mode-barcode">${msg("ppTotpBackToQr")}</a>
                    <#else>
                        <h2 class="pp-step-title">${msg("ppTotpStep2Title")}</h2>
                        <div class="pp-qr-row">
                            <div class="pp-qr">
                                <@qr.qrCode id="kc-totp-secret-qr-code" content=totp.totpSecretQrCode alt=msg("ppTotpStep2Title")></@qr.qrCode>
                            </div>
                            <div>
                                <p class="pp-step-text">${msg("ppTotpStep2Text")}</p>
                                <a class="pp-link" href="${totp.manualUrl}" id="mode-manual">${msg("ppTotpCantScan")}</a>
                            </div>
                        </div>
                    </#if>
                </div>
            </li>

            <li class="pp-step">
                <span class="pp-step-num" aria-hidden="true">3</span>
                <div class="pp-step-body">
                    <h2 class="pp-step-title">${msg("ppTotpStep3Title")}</h2>
                    <form action="${url.loginAction}" id="kc-totp-settings-form" class="pp-totp-form" method="post" novalidate="novalidate">
                        <label class="pp-label" for="totp">${msg("authenticatorCode")}</label>
                        <input class="pp-code" type="text" required id="totp" name="totp" autocomplete="one-time-code"
                               inputmode="numeric" maxlength="${totp.policy.digits}" placeholder="000000" autofocus
                               aria-invalid="<#if messagesPerField.existsError('totp')>true</#if>"
                               <#if messagesPerField.existsError('totp')>aria-describedby="input-error-otp-code"</#if> />
                        <#if messagesPerField.existsError('totp')>
                            <span id="input-error-otp-code" class="pp-error" aria-live="polite">${messagesPerField.get('totp')}</span>
                        </#if>
                        <input type="hidden" id="totpSecret" name="totpSecret" value="${totp.totpSecret}" />
                        <#if mode??><input type="hidden" id="mode" name="mode" value="${mode}"/></#if>

                        <label class="pp-label" for="userLabel">
                            ${msg("ppTotpDeviceName")}<#if totp.otpCredentials?size gte 1> *<#else> <span class="pp-optional">${msg("ppOptional")}</span></#if>
                        </label>
                        <input class="pp-input" type="text" id="userLabel" name="userLabel" autocomplete="off" placeholder="${msg("ppTotpDevicePlaceholder")}"
                               aria-invalid="<#if messagesPerField.existsError('userLabel')>true</#if>" />
                        <#if messagesPerField.existsError('userLabel')>
                            <span id="input-error-otp-label" class="pp-error" aria-live="polite">${messagesPerField.get('userLabel')}</span>
                        </#if>

                        <div class="pp-logout-others"><@passwordCommons.logoutOtherSessions/></div>

                        <div class="pp-actions">
                            <button class="pp-btn pp-btn-primary" type="submit" id="saveTOTPBtn">${msg("ppTotpSubmit")}</button>
                            <#if isAppInitiatedAction??>
                                <button class="pp-btn pp-btn-secondary" type="submit" id="cancelTOTPBtn" name="cancel-aia" value="true">${msg("doCancel")}</button>
                            </#if>
                        </div>
                    </form>
                </div>
            </li>
        </ol>
    </#if>
</@layout.registrationLayout>
