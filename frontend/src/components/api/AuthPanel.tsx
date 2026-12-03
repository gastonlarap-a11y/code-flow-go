import { useMemo } from "react";
import { ShieldCheck } from "lucide-react";
import { Select } from "../common/Select";
import { AuthField, Grid, Note, Row } from "./auth/authForm";
import { JwtFields } from "./auth/JwtFields";
import { OAuth2Fields } from "./auth/OAuth2Fields";
import { useVariableContext } from "../../state/apiStore";
import { useApiTabsStore } from "../../state/apiTabsStore";
import { useApiTreeStore } from "../../state/apiTreeStore";
import { useT } from "../../state/languageStore";
import { resolveEffectiveAuth } from "../../lib/api/auth";
import type { VariableContext } from "../../lib/api/variables";
import { defaultAuth } from "../../types/api";
import type { TranslationKey } from "../../lib/i18n/translations";
import type { ApiCollection, ApiFolder, AuthConfig, AuthType } from "../../types/api";

// The request's Auth tab: the type picker, the inherited-from view, and the form for each type.
// The JWT and OAuth 2 forms are large enough to live in `auth/`, beside the shared field pieces.

const TYPE_ORDER: AuthType[] = [
  "inherit",
  "none",
  "basic",
  "bearer",
  "apikey",
  "digest",
  "oauth2",
  "jwt",
  "awsv4",
];

const TYPE_LABELS: Record<AuthType, TranslationKey> = {
  inherit: "api.auth.inherit",
  none: "api.auth.none",
  basic: "api.auth.basic",
  bearer: "api.auth.bearer",
  apikey: "api.auth.apikey",
  digest: "api.auth.digest",
  oauth2: "api.auth.oauth2",
  jwt: "api.auth.jwt",
  awsv4: "api.auth.awsv4",
};

export function AuthPanel({ tabId }: { tabId: string }) {
  const t = useT();
  const tab = useApiTabsStore((s) => s.openTabs.find((entry) => entry.id === tabId));
  const updateDraft = useApiTabsStore((s) => s.updateDraft);
  const collections = useApiTreeStore((s) => s.collections);
  const folders = useApiTreeStore((s) => s.folders);
  const collectionId = tab?.collectionId ?? null;
  const folderId = tab?.folderId ?? null;

  const ctx = useVariableContext(collectionId);

  /** The same walk `apiStore.authChainForTab` does, but keeping each level's name so the panel
   * can say *which* folder or collection the inherited config came from. */
  const ancestors = useMemo(
    () => ancestorAuths(folders, collections, collectionId, folderId),
    [folders, collections, collectionId, folderId],
  );

  const auth = tab?.draft.auth ?? defaultAuth("inherit");
  const patch = (next: AuthConfig) => updateDraft(tabId, { auth: next });

  if (!tab) return <div className="h-full" />;

  const source = ancestors.find((entry) => entry.auth !== null && entry.auth.type !== "inherit") ?? null;
  const inherited = resolveEffectiveAuth(ancestors.map((entry) => entry.auth));

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 overflow-auto p-3">
      <Grid>
        <Row label={t("api.auth.type")}>
          <Select
            size="sm"
            className="max-w-[240px]"
            ariaLabel={t("api.auth.type")}
            value={auth.type}
            onChange={(value) => patch({ ...auth, type: value as AuthType })}
            options={TYPE_ORDER.map((type) => ({ value: type, label: t(TYPE_LABELS[type]) }))}
          />
        </Row>
      </Grid>

      {auth.type === "inherit" ? (
        <div className="flex flex-col gap-2 rounded-lg border border-[var(--cf-border)] bg-[var(--cf-surface)] p-3">
          {source ? (
            <>
              <p className="flex items-center gap-1.5 text-ui text-[var(--cf-text)]">
                <ShieldCheck size={13} className="text-[var(--cf-accent)]" />
                {t("api.auth.inheritedFrom", { name: source.name })}
                <span className="text-[var(--cf-text-muted)]">· {t(TYPE_LABELS[inherited.type])}</span>
              </p>
              <Note>{t("api.auth.inheritedReadOnly")}</Note>
              <AuthFields auth={inherited} onChange={() => {}} ctx={ctx} tabId={tabId} readOnly />
            </>
          ) : (
            <Note>{t("api.auth.inheritedNone")}</Note>
          )}
        </div>
      ) : (
        <AuthFields auth={auth} onChange={patch} ctx={ctx} tabId={tabId} readOnly={false} />
      )}
    </div>
  );
}

/** Request → folders (innermost first) → collection, each with the name to blame it on. */
function ancestorAuths(
  folders: ApiFolder[],
  collections: ApiCollection[],
  collectionId: string | null,
  folderId: string | null,
): { name: string; auth: AuthConfig | null }[] {
  const chain: { name: string; auth: AuthConfig | null }[] = [];
  const seen = new Set<string>();
  let current = folderId;
  while (current !== null && !seen.has(current)) {
    seen.add(current);
    const folder = folders.find((entry) => entry.id === current);
    if (!folder) break;
    chain.push({ name: folder.name, auth: parseAuthBlob(folder.auth) });
    current = folder.parent_id;
  }
  const collection = collections.find((entry) => entry.id === collectionId);
  if (collection) chain.push({ name: collection.name, auth: parseAuthBlob(collection.auth) });
  return chain;
}

function parseAuthBlob(json: string): AuthConfig | null {
  if (!json) return null;
  try {
    return JSON.parse(json) as AuthConfig;
  } catch {
    return null;
  }
}

function AuthFields({
  auth,
  onChange,
  ctx,
  tabId,
  readOnly,
}: {
  auth: AuthConfig;
  onChange: (next: AuthConfig) => void;
  ctx: VariableContext;
  tabId: string;
  readOnly: boolean;
}) {
  const t = useT();
  const field = (value: string, set: (next: string) => void, secret = false, placeholder?: string) => (
    <AuthField
      value={value}
      onChange={set}
      ctx={ctx}
      secret={secret}
      readOnly={readOnly}
      placeholder={placeholder}
    />
  );

  switch (auth.type) {
    case "inherit":
    case "none":
      return <Note>{t("api.auth.none")}</Note>;

    case "basic":
    case "digest": {
      const config = auth.type === "basic" ? auth.basic : auth.digest;
      const set = (patch: { username?: string; password?: string }) =>
        onChange(
          auth.type === "basic"
            ? { ...auth, basic: { ...auth.basic, ...patch } }
            : { ...auth, digest: { ...auth.digest, ...patch } },
        );
      return (
        <div className="flex flex-col gap-2">
          <Grid>
            <Row label={t("api.auth.username")}>{field(config.username, (username) => set({ username }))}</Row>
            <Row label={t("api.auth.password")}>{field(config.password, (password) => set({ password }), true)}</Row>
          </Grid>
          {auth.type === "digest" && <Note>{t("api.auth.digestAtSend")}</Note>}
        </div>
      );
    }

    case "bearer":
      return (
        <Grid>
          <Row label={t("api.auth.token")}>
            {field(auth.bearer.token, (token) => onChange({ ...auth, bearer: { token } }), true)}
          </Row>
        </Grid>
      );

    case "apikey":
      return (
        <Grid>
          <Row label={t("api.key")}>
            {field(auth.apikey.key, (key) => onChange({ ...auth, apikey: { ...auth.apikey, key } }))}
          </Row>
          <Row label={t("api.value")}>
            {field(auth.apikey.value, (value) => onChange({ ...auth, apikey: { ...auth.apikey, value } }), true)}
          </Row>
          <Row label={t("api.auth.addTo")}>
            <Select
              size="sm"
              className="max-w-[200px]"
              disabled={readOnly}
              ariaLabel={t("api.auth.addTo")}
              value={auth.apikey.addTo}
              onChange={(value) =>
                onChange({ ...auth, apikey: { ...auth.apikey, addTo: value as "header" | "query" } })
              }
              options={[
                { value: "header", label: t("api.auth.header") },
                { value: "query", label: t("api.auth.queryParams") },
              ]}
            />
          </Row>
        </Grid>
      );

    case "jwt":
      return (
        <JwtFields
          jwt={auth.jwt}
          onChange={(jwt) => onChange({ ...auth, jwt })}
          ctx={ctx}
          tabId={tabId}
          readOnly={readOnly}
        />
      );

    case "awsv4":
      return (
        <div className="flex flex-col gap-2">
          <Grid>
            <Row label={t("api.auth.accessKey")}>
              {field(auth.awsv4.accessKey, (accessKey) => onChange({ ...auth, awsv4: { ...auth.awsv4, accessKey } }))}
            </Row>
            <Row label={t("api.auth.secretKey")}>
              {field(
                auth.awsv4.secretKey,
                (secretKey) => onChange({ ...auth, awsv4: { ...auth.awsv4, secretKey } }),
                true,
              )}
            </Row>
            <Row label={t("api.auth.sessionToken")}>
              {field(
                auth.awsv4.sessionToken,
                (sessionToken) => onChange({ ...auth, awsv4: { ...auth.awsv4, sessionToken } }),
                true,
              )}
            </Row>
            <Row label={t("api.auth.region")}>
              {field(auth.awsv4.region, (region) => onChange({ ...auth, awsv4: { ...auth.awsv4, region } }), false, "us-east-1")}
            </Row>
            <Row label={t("api.auth.service")}>
              {field(auth.awsv4.service, (service) => onChange({ ...auth, awsv4: { ...auth.awsv4, service } }), false, "execute-api")}
            </Row>
          </Grid>
          <Note>{t("api.auth.awsSignedAtSend")}</Note>
        </div>
      );

    case "oauth2":
      return (
        <OAuth2Fields
          oauth2={auth.oauth2}
          onChange={(oauth2) => onChange({ ...auth, oauth2 })}
          ctx={ctx}
          readOnly={readOnly}
        />
      );
  }
}
