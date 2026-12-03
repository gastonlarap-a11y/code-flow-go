import { useEffect, useState } from "react";
import { Editor, OVERFLOW_SAFE_OPTIONS } from "../../../lib/monacoEditor";
import { Select } from "../../common/Select";
import { Checkbox } from "../../common/Checkbox";
import { RevealToggle } from "../RevealToggle";
import { AuthField, Grid, Note, Row } from "./authForm";
import { useThemeStore } from "../../../state/themeStore";
import { useT } from "../../../state/languageStore";
import { applyAuth } from "../../../lib/api/auth";
import { resolve, type VariableContext } from "../../../lib/api/variables";
import { defaultAuth } from "../../../types/api";
import type { AuthConfig, JwtAlgorithm, JwtAuth } from "../../../types/api";

const JWT_ALGORITHMS: JwtAlgorithm[] = [
  "HS256",
  "HS384",
  "HS512",
  "RS256",
  "RS384",
  "RS512",
  "ES256",
  "ES384",
];

export function JwtFields({
  jwt,
  onChange,
  ctx,
  tabId,
  readOnly,
}: {
  jwt: JwtAuth;
  onChange: (next: JwtAuth) => void;
  ctx: VariableContext;
  tabId: string;
  readOnly: boolean;
}) {
  const t = useT();
  const monacoTheme = useThemeStore((s) => s.monacoTheme);

  const jsonEditor = (kind: "header" | "payload", value: string, set: (next: string) => void) => (
    <div className="overflow-hidden rounded-md border border-[var(--cf-border)]">
      <Editor
        height={110}
        language="json"
        // Its own scheme, like `cf-editor:` for repo files, so an API-client buffer is never
        // confused with an open file by anything walking Monaco's models.
        path={`cf-api-auth:/${tabId}/jwt-${kind}.json`}
        value={value}
        theme={monacoTheme}
        onChange={(next) => set(next ?? "")}
        options={{
          ...OVERFLOW_SAFE_OPTIONS,
          readOnly,
          minimap: { enabled: false },
          fontSize: 12,
          lineNumbers: "off",
          folding: false,
          automaticLayout: true,
          scrollBeyondLastLine: false,
          overviewRulerLanes: 0,
          padding: { top: 6, bottom: 6 },
        }}
      />
    </div>
  );

  return (
    <div className="flex flex-col gap-2">
      <Grid>
        <Row label={t("api.auth.algorithm")}>
          <Select
            size="sm"
            className="max-w-[160px]"
            disabled={readOnly}
            ariaLabel={t("api.auth.algorithm")}
            value={jwt.algorithm}
            onChange={(value) => onChange({ ...jwt, algorithm: value as JwtAlgorithm })}
            options={JWT_ALGORITHMS.map((algorithm) => ({ value: algorithm, label: algorithm }))}
          />
        </Row>
        <Row label={t("api.auth.secret")}>
          <div className="flex flex-col gap-1.5">
            <AuthField
              value={jwt.secret}
              onChange={(secret) => onChange({ ...jwt, secret })}
              ctx={ctx}
              secret
              readOnly={readOnly}
            />
            <label className="flex cursor-pointer items-center gap-1.5 text-badge text-[var(--cf-text-muted)]">
              <Checkbox
                checked={jwt.secretBase64}
                disabled={readOnly}
                onChange={(secretBase64) => onChange({ ...jwt, secretBase64 })}
              />
              {t("api.auth.secretBase64")}
            </label>
          </div>
        </Row>
        <Row label={t("api.auth.header")}>
          {jsonEditor("header", jwt.headerJson, (headerJson) => onChange({ ...jwt, headerJson }))}
        </Row>
        <Row label={t("api.auth.payload")}>
          {jsonEditor("payload", jwt.payloadJson, (payloadJson) => onChange({ ...jwt, payloadJson }))}
        </Row>
        <Row label={t("api.auth.addTo")}>
          <Select
            size="sm"
            className="max-w-[200px]"
            disabled={readOnly}
            ariaLabel={t("api.auth.addTo")}
            value={jwt.addTo}
            onChange={(value) => onChange({ ...jwt, addTo: value as "header" | "query" })}
            options={[
              { value: "header", label: t("api.auth.header") },
              { value: "query", label: t("api.auth.queryParams") },
            ]}
          />
        </Row>
        {jwt.addTo === "header" ? (
          <Row label={t("api.auth.headerPrefix")}>
            <AuthField
              value={jwt.headerPrefix}
              onChange={(headerPrefix) => onChange({ ...jwt, headerPrefix })}
              ctx={ctx}
              readOnly={readOnly}
              placeholder="Bearer"
            />
          </Row>
        ) : (
          <Row label={t("api.auth.queryParamName")}>
            <AuthField
              value={jwt.queryParamName}
              onChange={(queryParamName) => onChange({ ...jwt, queryParamName })}
              ctx={ctx}
              readOnly={readOnly}
              placeholder="token"
            />
          </Row>
        )}
      </Grid>
      <JwtPreview jwt={jwt} ctx={ctx} />
    </div>
  );
}

/** Signs the claims as they stand and shows the result.
 *
 * Without this the only way to find out that the payload has a typo, that the secret isn't really
 * base64 or that the PEM is PKCS#1 is to send the request and read the server's 401. */
function JwtPreview({ jwt, ctx }: { jwt: JwtAuth; ctx: VariableContext }) {
  const t = useT();
  const [result, setResult] = useState<{ token: string } | { error: string } | null>(null);
  const [revealed, setRevealed] = useState(false);

  const { algorithm, secret, secretBase64, headerJson, payloadJson } = jwt;

  useEffect(() => {
    let cancelled = false;
    // Signing is a WebCrypto round trip on every keystroke otherwise, and half-typed JSON would
    // flash an error for as long as it takes to finish the object.
    const timer = setTimeout(() => {
      const base = defaultAuth("jwt");
      const probe: AuthConfig = {
        ...base,
        jwt: {
          ...base.jwt,
          algorithm,
          secretBase64,
          // Variables are interpolated by `resolveRequest` at send time; doing it here too is what
          // makes the preview the token that will actually go out.
          secret: resolve(secret, ctx),
          headerJson: resolve(headerJson, ctx),
          payloadJson: resolve(payloadJson, ctx),
          // Asking for the query placement returns the bare token instead of one wrapped in
          // whatever header prefix is configured — `applyAuth` is the only exported way in.
          addTo: "query",
          queryParamName: "token",
        },
      };
      void applyAuth(probe, { method: "GET", url: "", bodyText: "" })
        .then((applied) => {
          if (!cancelled) setResult({ token: applied.queryParams[0]?.[1] ?? "" });
        })
        .catch((error: unknown) => {
          if (!cancelled) setResult({ error: error instanceof Error ? error.message : String(error) });
        });
    }, 300);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
    // Built from the five fields rather than from `jwt` itself: those are the only ones that
    // change the signature, and the object's identity changes on every keystroke in the panel.
  }, [algorithm, secret, secretBase64, headerJson, payloadJson, ctx]);

  if (result === null) return null;

  return (
    <div className="rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] p-2">
      <div className="mb-1 flex items-center justify-between">
        <span className="text-badge font-medium text-[var(--cf-text-muted)]">{t("api.auth.jwtPreview")}</span>
        {"token" in result && result.token !== "" && (
          <RevealToggle revealed={revealed} onToggle={() => setRevealed((on) => !on)} />
        )}
      </div>
      {"error" in result ? (
        <Note tone="warning">{result.error}</Note>
      ) : (
        <p className="select-text break-all font-mono text-badge leading-[1.5] text-[var(--cf-text)]">
          {revealed ? result.token : maskToken(result.token)}
        </p>
      )}
    </div>
  );
}

/** Enough of the token to recognise it, not enough to leak it over a shoulder or a screen share. */
function maskToken(token: string): string {
  if (token.length <= 16) return "•".repeat(token.length);
  return `${token.slice(0, 8)}${"•".repeat(12)}${token.slice(-6)}`;
}
