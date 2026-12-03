import { useState } from "react";
import { RefreshCw, ShieldCheck } from "lucide-react";
import { Button } from "../../common/Button";
import { Select, type SelectItems } from "../../common/Select";
import { AuthField, Grid, Note, Row } from "./authForm";
import { useApiSettingsStore } from "../../../state/apiSettingsStore";
import { useT } from "../../../state/languageStore";
import { pushErrorToast, useToastStore } from "../../../state/toastStore";
import { fetchOAuth2Token, isOAuth2TokenExpired } from "../../../lib/api/auth";
import type { VariableContext } from "../../../lib/api/variables";
import type { TranslationKey } from "../../../lib/i18n/translations";
import type { ApiSettings, NetworkOptions, OAuth2Auth, OAuth2GrantType } from "../../../types/api";

/** Which OAuth 2 fields each grant actually uses — showing all of them for every grant is how
 * Postman's OAuth form ends up asking for a client secret in the implicit flow. */
type OAuth2Field =
  | "authUrl"
  | "accessTokenUrl"
  | "clientId"
  | "clientSecret"
  | "username"
  | "password"
  | "redirectUri"
  | "scope"
  | "state"
  | "audience"
  | "resource"
  | "clientAuth";

const GRANTS: {
  id: OAuth2GrantType;
  label: TranslationKey;
  /** `auth.ts` implements the back-channel grants only; the rest need a browser redirect. */
  supported: boolean;
  fields: OAuth2Field[];
}[] = [
  {
    id: "authorization_code",
    label: "api.auth.grant.authorizationCode",
    supported: false,
    fields: ["authUrl", "accessTokenUrl", "clientId", "clientSecret", "redirectUri", "scope", "state", "clientAuth"],
  },
  {
    id: "authorization_code_pkce",
    label: "api.auth.grant.pkce",
    supported: false,
    fields: ["authUrl", "accessTokenUrl", "clientId", "clientSecret", "redirectUri", "scope", "state", "clientAuth"],
  },
  {
    id: "client_credentials",
    label: "api.auth.grant.clientCredentials",
    supported: true,
    fields: ["accessTokenUrl", "clientId", "clientSecret", "scope", "audience", "resource", "clientAuth"],
  },
  {
    id: "password",
    label: "api.auth.grant.password",
    supported: true,
    fields: ["accessTokenUrl", "username", "password", "clientId", "clientSecret", "scope", "clientAuth"],
  },
  {
    id: "implicit",
    label: "api.auth.grant.implicit",
    supported: false,
    fields: ["authUrl", "clientId", "redirectUri", "scope", "state"],
  },
];

export function OAuth2Fields({
  oauth2,
  onChange,
  ctx,
  readOnly,
}: {
  oauth2: OAuth2Auth;
  onChange: (next: OAuth2Auth) => void;
  ctx: VariableContext;
  readOnly: boolean;
}) {
  const t = useT();
  const settings = useApiSettingsStore((s) => s.settings);
  const [busy, setBusy] = useState(false);

  const grant = GRANTS.find((entry) => entry.id === oauth2.grantType) ?? GRANTS[2]!;
  const shows = (field: OAuth2Field) => grant.fields.includes(field);
  const hasRefreshToken = oauth2.refreshToken.trim() !== "";
  const expired = isOAuth2TokenExpired(oauth2);

  const requestToken = async (viaRefresh: boolean) => {
    setBusy(true);
    try {
      const config: OAuth2Auth = viaRefresh
        ? // `fetchOAuth2Token` only maps a stored refresh token onto the `refresh_token` grant for
          // the redirect flows; naming one here is how its public API is asked to exchange the
          // token we already hold instead of minting a brand new one.
          { ...oauth2, grantType: "authorization_code" }
        : oauth2;
      const token = await fetchOAuth2Token(config, tokenNetworkOptions(settings));
      onChange({
        ...oauth2,
        accessToken: token.accessToken,
        refreshToken: token.refreshToken,
        expiresAt: token.expiresAt,
      });
      useToastStore.getState().pushToast(t("api.auth.tokenObtained"), "success");
    } catch (error) {
      pushErrorToast(
        t("api.auth.tokenFailed", { error: error instanceof Error ? error.message : String(error) }),
      );
    } finally {
      setBusy(false);
    }
  };

  const text = (value: string, set: (next: string) => void, secret = false, placeholder?: string) => (
    <AuthField
      value={value}
      onChange={set}
      ctx={ctx}
      secret={secret}
      readOnly={readOnly}
      placeholder={placeholder}
    />
  );

  const grantOptions: SelectItems = GRANTS.map((entry) => ({
    value: entry.id,
    label: entry.supported ? t(entry.label) : `${t(entry.label)} — ${t("api.auth.grantUnsupported")}`,
    disabled: !entry.supported,
  }));

  return (
    <div className="flex flex-col gap-2">
      <Grid>
        <Row label={t("api.auth.grantType")}>
          <Select
            size="sm"
            className="max-w-[320px]"
            disabled={readOnly}
            ariaLabel={t("api.auth.grantType")}
            value={oauth2.grantType}
            onChange={(value) => onChange({ ...oauth2, grantType: value as OAuth2GrantType })}
            options={grantOptions}
          />
        </Row>

        {shows("authUrl") && (
          <Row label={t("api.auth.authUrl")}>{text(oauth2.authUrl, (authUrl) => onChange({ ...oauth2, authUrl }))}</Row>
        )}
        {shows("accessTokenUrl") && (
          <Row label={t("api.auth.accessTokenUrl")}>
            {text(oauth2.accessTokenUrl, (accessTokenUrl) => onChange({ ...oauth2, accessTokenUrl }))}
          </Row>
        )}
        {shows("clientId") && (
          <Row label={t("api.auth.clientId")}>{text(oauth2.clientId, (clientId) => onChange({ ...oauth2, clientId }))}</Row>
        )}
        {shows("clientSecret") && (
          <Row label={t("api.auth.clientSecret")}>
            {text(oauth2.clientSecret, (clientSecret) => onChange({ ...oauth2, clientSecret }), true)}
          </Row>
        )}
        {shows("username") && (
          <Row label={t("api.auth.username")}>{text(oauth2.username, (username) => onChange({ ...oauth2, username }))}</Row>
        )}
        {shows("password") && (
          <Row label={t("api.auth.password")}>
            {text(oauth2.password, (password) => onChange({ ...oauth2, password }), true)}
          </Row>
        )}
        {shows("redirectUri") && (
          <Row label={t("api.auth.redirectUri")}>
            {text(oauth2.redirectUri, (redirectUri) => onChange({ ...oauth2, redirectUri }))}
          </Row>
        )}
        {shows("scope") && (
          <Row label={t("api.auth.scope")}>{text(oauth2.scope, (scope) => onChange({ ...oauth2, scope }))}</Row>
        )}
        {shows("state") && (
          <Row label={t("api.auth.state")}>{text(oauth2.state, (state) => onChange({ ...oauth2, state }))}</Row>
        )}
        {shows("audience") && (
          <Row label={t("api.auth.audience")}>{text(oauth2.audience, (audience) => onChange({ ...oauth2, audience }))}</Row>
        )}
        {shows("resource") && (
          <Row label={t("api.auth.resource")}>{text(oauth2.resource, (resource) => onChange({ ...oauth2, resource }))}</Row>
        )}
        {shows("clientAuth") && (
          <Row label={t("api.auth.clientAuth")}>
            <Select
              size="sm"
              className="max-w-[280px]"
              disabled={readOnly}
              ariaLabel={t("api.auth.clientAuth")}
              value={oauth2.clientAuth}
              onChange={(value) => onChange({ ...oauth2, clientAuth: value as "header" | "body" })}
              options={[
                { value: "header", label: t("api.auth.sendAsBasicHeader") },
                { value: "body", label: t("api.auth.sendInBody") },
              ]}
            />
          </Row>
        )}

        <Row label={t("api.auth.accessToken")}>
          {text(oauth2.accessToken, (accessToken) => onChange({ ...oauth2, accessToken }), true)}
        </Row>
        <Row label={t("api.auth.refreshToken")}>
          {text(oauth2.refreshToken, (refreshToken) => onChange({ ...oauth2, refreshToken }), true)}
        </Row>
        <Row label={t("api.auth.addTo")}>
          <Select
            size="sm"
            className="max-w-[200px]"
            disabled={readOnly}
            ariaLabel={t("api.auth.addTo")}
            value={oauth2.addTo}
            onChange={(value) => onChange({ ...oauth2, addTo: value as "header" | "query" })}
            options={[
              { value: "header", label: t("api.auth.header") },
              { value: "query", label: t("api.auth.queryParams") },
            ]}
          />
        </Row>
        {oauth2.addTo === "header" && (
          <Row label={t("api.auth.headerPrefix")}>
            {text(oauth2.headerPrefix, (headerPrefix) => onChange({ ...oauth2, headerPrefix }), false, "Bearer")}
          </Row>
        )}
      </Grid>

      {!readOnly && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="primary"
              size="sm"
              icon={ShieldCheck}
              pending={busy}
              disabled={!grant.supported && !hasRefreshToken}
              onClick={() => void requestToken(!grant.supported)}
            >
              {busy ? t("api.auth.gettingToken") : t("api.auth.getNewToken")}
            </Button>
            {hasRefreshToken && (
              <Button
                variant="secondary"
                size="sm"
                icon={RefreshCw}
                disabled={busy}
                onClick={() => void requestToken(true)}
              >
                {t("api.auth.refresh")}
              </Button>
            )}
            <span className="text-badge text-[var(--cf-text-muted)]">
              {oauth2.accessToken.trim() === ""
                ? t("api.auth.noToken")
                : expired
                  ? t("api.auth.tokenExpired")
                  : oauth2.expiresAt > 0
                    ? t("api.auth.tokenExpires", { when: new Date(oauth2.expiresAt * 1000).toLocaleString() })
                    : ""}
            </span>
          </div>
          {!grant.supported && <Note tone="warning">{t("api.auth.grantUnsupportedHint")}</Note>}
        </>
      )}
    </div>
  );
}

/** The token call is a back-channel POST to the identity provider, not to the request's own host:
 * the cookie jar and the per-host client certificate are matched against the *request* URL, so
 * neither applies here, while the proxy and the custom CA are network-wide and do. */
function tokenNetworkOptions(settings: ApiSettings): NetworkOptions {
  return {
    timeout_ms: settings.timeoutMs,
    follow_redirects: settings.followRedirects,
    max_redirects: settings.maxRedirects,
    verify_ssl: settings.verifySsl,
    keep_auth_on_redirect: false,
    proxy_url: settings.proxyEnabled ? settings.proxyUrl : "",
    client_cert_path: "",
    client_cert_password: "",
    ca_cert_path: settings.caCertPath,
    cookies: [],
    max_response_bytes: 1024 * 1024,
  };
}
