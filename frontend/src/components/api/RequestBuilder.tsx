import { useEffect, useRef, useState } from "react";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { ChevronRight, Download, Loader2, Save, Send } from "lucide-react";
import { Select } from "../common/Select";
import { Button } from "../common/Button";
import { Tooltip } from "../common/Tooltip";
import { IconButton } from "../common/IconButton";
import { Tabs } from "../common/Tabs";
import { tabPanelProps } from "../common/tabIds";
import { ResizeHandle } from "../common/ResizeHandle";
import { StopSquare } from "../../lib/ui/icons";
import { KeyValueTable } from "./KeyValueTable";
import { VariableInput } from "./VariableInput";
import { badgeColor, badgeLabel } from "./methodStyle";
import { AuthPanel } from "./AuthPanel";
import { BodyPanel } from "./BodyPanel";
import { GraphqlPanel } from "./GraphqlPanel";
import { ScriptsPanel } from "./ScriptsPanel";
import { RequestSettingsPanel } from "./RequestSettingsPanel";
import { ResponsePanel } from "./ResponsePanel";
import { StreamPanel } from "./StreamPanel";
import { GrpcPanel } from "./GrpcPanel";
import { registerTabActions, type TabActions } from "./tabActions";
import { buildImplicitHeaders, resolveRequest, sendResolved } from "../../lib/api/send";
import { runPostResponseScript, runPreRequestScript, type SandboxScopes } from "../../lib/api/sandbox";
import { looksLikeCurl, parseCurl } from "../../lib/api/importers";
import {
  applyParamsToUrl,
  breadcrumbFor,
  downloadNameFor,
  failureResponse,
  folderOptions,
  formatBytes,
  forHistory,
  newId,
  syncParamsFromUrl,
  syncPathVarsFromUrl,
} from "../../lib/api/requestEditor";
import { PROTOCOL_NAMES, switchProtocol } from "../../lib/api/protocol";
import { apiCancelHttp, apiSaveFile } from "../../lib/ipc/apiCommands";
import { useApiSettingsStore } from "../../state/apiSettingsStore";
import { useApiCookieStore } from "../../state/apiCookieStore";
import { useApiHistoryStore } from "../../state/apiHistoryStore";
import { getAuthChainForTab, getVariableContext, useApiStore, useVariableContext } from "../../state/apiStore";
import { useApiEnvironmentStore } from "../../state/apiEnvironmentStore";
import { useApiTabsStore } from "../../state/apiTabsStore";
import { useApiTreeStore } from "../../state/apiTreeStore";
import { useApiRuntimeStore } from "../../state/apiRuntimeStore";
import { useLayoutStore } from "../../state/layoutStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import { API_PROTOCOLS, emptyKeyValue, HTTP_METHODS, STREAMING_PROTOCOLS } from "../../types/api";
import type {
  ApiProtocol,
  ApiResponse,
  ApiRequestSpec,
  ConsoleLine,
  KeyValue,
  ParsedCookie,
  ResolvedRequest,
  TestResult,
} from "../../types/api";
import type { TranslationKey } from "../../lib/i18n/translations";

/**
 * The centre of the API client: name row, URL bar, the request editor's tab strip, and the
 * response pane below a draggable splitter.
 *
 * The one thing worth reading before changing anything here is the URL ↔ params relationship.
 * They are two views of the same data, and each direction is handled in the handler that owns the
 * edit — never in an effect that watches the draft. An effect would fire on *both* edits and race
 * the user's caret: the field they are typing into would be rewritten from the other view a frame
 * later, which is exactly how two-way binding usually goes wrong.
 */

type PanelId = "params" | "auth" | "headers" | "body" | "pre" | "tests" | "settings" | "docs";

const MIN_RESPONSE_HEIGHT = 140;
const MAX_RESPONSE_HEIGHT = 900;
const IMPLICIT_HEADER_DEBOUNCE_MS = 250;

const INPUT_SHELL =
  "rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] focus-within:border-[var(--cf-accent)]";

const URL_PLACEHOLDERS: Record<ApiProtocol, TranslationKey> = {
  http: "api.urlPlaceholder",
  graphql: "api.urlPlaceholder",
  websocket: "api.wsUrlPlaceholder",
  socketio: "api.wsUrlPlaceholder",
  mqtt: "api.mqttUrlPlaceholder",
  grpc: "api.grpcUrlPlaceholder",
};

const PANEL_LABELS: Record<PanelId, TranslationKey> = {
  params: "api.tab.params",
  auth: "api.tab.authorization",
  headers: "api.tab.headers",
  body: "api.tab.body",
  pre: "api.tab.preRequest",
  tests: "api.tab.tests",
  settings: "api.tab.settings",
  docs: "api.tab.docs",
};

const PANEL_ORDER: PanelId[] = ["params", "auth", "headers", "body", "pre", "tests", "settings", "docs"];

function enabledCount(rows: KeyValue[]): number {
  return rows.filter((row) => row.enabled && row.key.trim() !== "").length;
}

/** Whether the request's per-request settings override anything at all. */
function hasOverrides(spec: ApiRequestSpec): boolean {
  return Object.values(spec.settings).some((value) => value !== null);
}

// ---------------------------------------------------------------------------

export function RequestBuilder({ tabId }: { tabId: string }) {
  const t = useT();
  const tab = useApiTabsStore((s) => s.openTabs.find((item) => item.id === tabId) ?? null);
  const collections = useApiTreeStore((s) => s.collections);
  const folders = useApiTreeStore((s) => s.folders);
  const sending = useApiRuntimeStore((s) => s.sending[tabId] ?? false);
  const responseHeight = useLayoutStore((s) => s.sizes.apiResponseHeight);
  const setSize = useLayoutStore((s) => s.setSize);
  const commitSize = useLayoutStore((s) => s.commitSize);
  const pushToast = useToastStore((s) => s.pushToast);

  const [panel, setPanel] = useState<PanelId>("params");
  const [savePicker, setSavePicker] = useState<{ collectionId: string; folderId: string } | null>(null);
  const [implicitHeaders, setImplicitHeaders] = useState<KeyValue[]>([]);
  const [showImplicit, setShowImplicit] = useState(false);
  const trackRef = useRef<string | null>(null);

  const collectionId = tab?.collectionId ?? null;
  const spec = tab?.draft ?? null;
  const protocol = spec?.protocol ?? "http";

  const variableContext = useVariableContext(collectionId);

  const update = (patch: Partial<ApiRequestSpec>) => useApiTabsStore.getState().updateDraft(tabId, patch);

  // ---------- saving ----------

  const save = async () => {
    const store = useApiTabsStore.getState();
    const current = store.openTabs.find((item) => item.id === tabId);
    if (!current) return;
    // A scratch tab that has never been filed has nowhere to go; that's the cue for the picker,
    // not an error.
    if (current.requestId === null && current.collectionId === null) {
      const first = useApiTreeStore.getState().collections[0];
      setSavePicker({ collectionId: first?.id ?? "", folderId: "" });
      return;
    }
    if (await store.saveTab(tabId)) pushToast(t("api.toast.requestSaved"), "success");
  };

  const saveToTarget = async () => {
    if (!savePicker || savePicker.collectionId === "") return;
    const saved = await useApiTabsStore.getState().saveTab(tabId, {
      collectionId: savePicker.collectionId,
      folderId: savePicker.folderId === "" ? null : savePicker.folderId,
    });
    setSavePicker(null);
    if (saved) pushToast(t("api.toast.requestSaved"), "success");
  };


  // ---------- auto-generated headers ----------

  useEffect(() => {
    if (panel !== "headers" || !spec) return;
    let cancelled = false;
    // Resolving is a full interpolate-and-sign pass; debounced so it doesn't run per keystroke.
    const timer = setTimeout(() => {
      void resolveRequest(
        spec,
        getVariableContext(collectionId),
        getAuthChainForTab(tabId),
        useApiSettingsStore.getState().settings,
        useApiCookieStore.getState().cookies,
      )
        .then((resolved) => {
          if (cancelled) return;
          setImplicitHeaders(
            buildImplicitHeaders(resolved).map(([key, value]) => ({
              ...emptyKeyValue(`implicit-${key}`),
              key,
              value,
            })),
          );
        })
        .catch(() => {
          // A body the resolver rejects (invalid GraphQL variables) means there is nothing
          // truthful to list; the explicit headers above are unaffected.
          if (!cancelled) setImplicitHeaders([]);
        });
    }, IMPLICIT_HEADER_DEBOUNCE_MS);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [panel, spec, collectionId, tabId]);

  // ---------- sending ----------

  const persistScopeWrites = async (before: SandboxScopes, after: SandboxScopes) => {
    const store = useApiEnvironmentStore.getState();
    const changed = (a: unknown, b: unknown) => JSON.stringify(a) !== JSON.stringify(b);
    if (changed(before.environment, after.environment)) {
      const env = store.environments.find((item) => item.id === store.activeEnvironmentId && !item.is_global);
      if (env) await store.updateEnvironment({ ...env, variables: JSON.stringify(after.environment) });
    }
    if (changed(before.global, after.global)) {
      const globals = store.environments.find((item) => item.is_global);
      if (globals) await store.updateEnvironment({ ...globals, variables: JSON.stringify(after.global) });
    }
    if (changed(before.collection, after.collection)) {
      const collection = useApiTreeStore.getState().collections.find((item) => item.id === collectionId);
      if (collection) await useApiTreeStore.getState().updateCollection({ ...collection, variables: JSON.stringify(after.collection) });
    }
  };

  const persistCookies = async (cookies: ParsedCookie[]) => {
    // A jar row belongs to a workspace, and the send this reply answers came from a tab in the
    // loaded one — so this is a type guard, not a case the user can reach.
    const workspaceId = useApiStore.getState().workspaceId;
    if (workspaceId === null) return;
    for (const cookie of cookies) {
      const store = useApiCookieStore.getState();
      const existing = store.cookies.find(
        (item) => item.domain === cookie.domain && item.path === cookie.path && item.name === cookie.name,
      );
      await store.upsertCookie({
        id: existing?.id ?? newId("cookie"),
        workspace_id: workspaceId,
        domain: cookie.domain,
        path: cookie.path,
        name: cookie.name,
        value: cookie.value,
        secure: cookie.secure,
        http_only: cookie.http_only,
        expires: cookie.expires,
        updated_at: new Date().toISOString(),
      });
    }
  };

  const recordHistory = async (response: ApiResponse, request: ResolvedRequest | null) => {
    const workspaceId = useApiStore.getState().workspaceId;
    if (!useApiSettingsStore.getState().settings.saveHistory || workspaceId === null) return;
    const current = useApiTabsStore.getState().openTabs.find((item) => item.id === tabId);
    if (!current) return;
    await useApiHistoryStore.getState().addHistory({
      id: newId("hist"),
      workspace_id: workspaceId,
      request_id: current.requestId,
      name: current.name || current.draft.url || t("api.untitledRequest"),
      protocol: current.draft.protocol,
      method: request?.method ?? current.draft.method,
      url: request?.url ?? current.draft.url,
      status: response.error === null ? response.status : null,
      duration_ms: response.duration_ms,
      size_bytes: response.size_bytes,
      snapshot: JSON.stringify({ request: current.draft, response: forHistory(response) }),
      created_at: new Date().toISOString(),
    });
  };

  const downloadBody = async (response: ApiResponse) => {
    if (response.body_base64 !== null) {
      // `apiSaveFile` writes text; dumping the base64 of a PNG into a file named `logo.png` would
      // be worse than refusing.
      pushErrorToast(t("api.response.binary", { size: formatBytes(response.size_bytes) }));
      return;
    }
    const path = await apiSaveFile(downloadNameFor(response.sent.url), response.body_text);
    if (path) pushToast(t("api.response.savedTo", { path }), "success");
  };

  const runSend = async (download: boolean) => {
    const store = useApiTabsStore.getState();
    const current = store.openTabs.find((item) => item.id === tabId);
    const runtime = useApiRuntimeStore.getState();
    if (!current || runtime.sending[tabId]) return;

    const trackId = newId("send");
    trackRef.current = trackId;
    runtime.setSending(tabId, true);
    runtime.setResponse(tabId, null);

    const before: SandboxScopes = getVariableContext(current.collectionId);
    let scopes = before;
    const consoleLines: ConsoleLine[] = [];
    const tests: TestResult[] = [];
    const startedAt = Date.now();
    let request: ResolvedRequest | null = null;

    const scriptError = (error: string): ConsoleLine => ({
      level: "error",
      text: t("api.scripts.error", { error }),
      at: Date.now(),
    });

    try {
      request = await resolveRequest(
        current.draft,
        scopes,
        getAuthChainForTab(tabId),
        useApiSettingsStore.getState().settings,
        useApiCookieStore.getState().cookies,
      );

      if (current.draft.preScript.trim() !== "") {
        // The pre-request script mutates `request` in place — that is how `pm.request.headers.add`
        // reaches the wire — so this must run against the object that is about to be sent.
        const pre = await runPreRequestScript(current.draft.preScript, { request, scopes });
        scopes = pre.scopes;
        consoleLines.push(...pre.console);
        tests.push(...pre.tests);
        if (pre.error) consoleLines.push(scriptError(pre.error));
      }

      const http = await sendResolved(request, trackId);
      let response: ApiResponse = {
        ...http,
        tests: [...tests],
        consoleLines: [...consoleLines],
        visualizer: null,
        error: null,
      };

      if (current.draft.postScript.trim() !== "") {
        const post = await runPostResponseScript(current.draft.postScript, { request, response, scopes });
        scopes = post.scopes;
        response = {
          ...response,
          tests: [...tests, ...post.tests],
          consoleLines: [...consoleLines, ...post.console, ...(post.error ? [scriptError(post.error)] : [])],
          visualizer: post.visualizer,
        };
      }

      useApiRuntimeStore.getState().setResponse(tabId, response);
      for (const line of response.consoleLines) useApiRuntimeStore.getState().pushConsole(line);
      await persistScopeWrites(before, scopes);
      await persistCookies(http.set_cookies);
      await recordHistory(response, request);
      if (download) await downloadBody(response);
    } catch (e) {
      const message = String(e);
      const response = failureResponse(message, request, Date.now() - startedAt, tests, [
        ...consoleLines,
        { level: "error", text: message, at: Date.now() },
      ]);
      useApiRuntimeStore.getState().setResponse(tabId, response);
      pushErrorToast(t("api.toast.sendFailed", { error: message }));
      await recordHistory(response, request);
    } finally {
      useApiRuntimeStore.getState().setSending(tabId, false);
      if (trackRef.current === trackId) trackRef.current = null;
    }
  };

  const cancelSend = () => {
    const trackId = trackRef.current;
    if (trackId) void apiCancelHttp(trackId).catch(() => {});
  };

  // `ApiView` owns ⌘S/⌘Enter, but only this component can carry them out. The ref is refreshed on
  // every commit and the registration is not, so the shortcut always runs against the current
  // draft without re-registering on every keystroke.
  const actionsRef = useLatestRef<TabActions>({
    save: () => void save(),
    send: () => {
      // The streaming and gRPC protocols have no Send: their panels own the connection, and
      // firing one from a keyboard shortcut would be a second source of truth for the socket.
      if (!spec || spec.url.trim() === "") return;
      if (STREAMING_PROTOCOLS.includes(protocol) || protocol === "grpc") return;
      void runSend(false);
    },
  });
  useEffect(
    () =>
      registerTabActions(tabId, {
        save: () => actionsRef.current.save(),
        send: () => actionsRef.current.send(),
      }),
    [tabId, actionsRef],
  );

  // ---------- URL ----------

  const importCurl = (text: string): boolean => {
    const parsed = parseCurl(text);
    if (!parsed || !spec) return false;
    // Scripts, docs and saved examples describe *this* request, not the pasted command — losing
    // them to a paste in the URL field would be an unpleasant surprise.
    update({
      ...parsed,
      preScript: spec.preScript,
      postScript: spec.postScript,
      description: spec.description,
      examples: spec.examples,
    });
    pushToast(t("api.toast.curlDetected"), "success");
    return true;
  };

  const onUrlChange = (next: string) => {
    if (!spec) return;
    // `onPaste` is the reliable detection path; this catches the ways text lands in an input
    // without a paste event (a text drop, autofill). It is gated on a jump no keystroke can
    // produce, so typing `curl h` into the field can't blow the request away mid-word.
    if (next.length - spec.url.length > 12 && looksLikeCurl(next) && importCurl(next)) return;
    update({
      url: next,
      params: syncParamsFromUrl(next, spec.params),
      pathVars: syncPathVarsFromUrl(next, spec.pathVars),
    });
  };

  const onParamsChange = (rows: KeyValue[]) => {
    if (!spec) return;
    update({ params: rows, url: applyParamsToUrl(spec.url, rows) });
  };

  if (!tab || !spec) return <div className="h-full" />;

  const isStreaming = STREAMING_PROTOCOLS.includes(protocol);
  const isGrpc = protocol === "grpc";
  const crumbs = breadcrumbFor(collections, folders, tab.collectionId, tab.folderId);

  const badgeCount = (id: PanelId): string | null => {
    switch (id) {
      case "params": {
        const total = enabledCount(spec.params) + enabledCount(spec.pathVars);
        return total > 0 ? String(total) : null;
      }
      case "headers": {
        const total = enabledCount(spec.headers);
        return total > 0 ? String(total) : null;
      }
      default:
        return null;
    }
  };

  const badgeDot = (id: PanelId): boolean => {
    switch (id) {
      case "auth":
        return spec.auth.type !== "inherit" && spec.auth.type !== "none";
      case "body":
        return spec.body.mode !== "none";
      case "pre":
        return spec.preScript.trim() !== "";
      case "tests":
        return spec.postScript.trim() !== "";
      case "settings":
        return hasOverrides(spec);
      case "docs":
        return spec.description.trim() !== "";
      default:
        return false;
    }
  };

  // A count says strictly more than a dot, so a section that can be counted shows the number and
  // the rest fall back to "there is something in here".
  const panelOptions = PANEL_ORDER.map((id) => {
    const count = badgeCount(id);
    const labelKey: TranslationKey =
      id === "body" && protocol === "graphql" ? "api.tab.query" : PANEL_LABELS[id];
    return count !== null
      ? { id, labelKey, badge: count }
      : { id, labelKey, dot: badgeDot(id) };
  });

  return (
    <div className="flex h-full min-h-0 flex-col">
      {/* ---------- name row ---------- */}
      <div className="flex shrink-0 items-center gap-2 border-b border-[var(--cf-border)] px-3 py-1.5">
        <input
          type="text"
          value={tab.name}
          spellCheck={false}
          placeholder={t("api.untitledRequest")}
          aria-label={t("api.untitledRequest")}
          onChange={(e) => useApiTabsStore.getState().renameTab(tabId, e.target.value)}
          className="min-w-0 max-w-[280px] flex-none rounded bg-transparent px-1 py-0.5 text-body font-medium text-[var(--cf-text)] outline-none placeholder:text-[var(--cf-text-muted)] focus:bg-[var(--cf-surface)]"
        />
        {crumbs.length > 0 && (
          <span className="flex min-w-0 items-center gap-1 truncate text-badge text-[var(--cf-text-muted)]">
            {crumbs.map((crumb, index) => (
              <span key={`${crumb}-${index}`} className="flex items-center gap-1">
                {index > 0 && <ChevronRight size={11} className="shrink-0" />}
                <span className="truncate">{crumb}</span>
              </span>
            ))}
          </span>
        )}
        <div className="flex-1" />
        {/* Sits with the name rather than in the URL bar because it retargets the whole request,
            not just how it's addressed — and because the URL bar swaps its own controls per
            protocol, so a picker living there would be rearranging the row it belongs to. */}
        <Tooltip label={t("api.changeProtocol")}>
          <div className="w-[136px] shrink-0">
            <Select
            size="sm"
            value={spec.protocol}
            onChange={(value) => update(switchProtocol(spec, value as ApiProtocol))}
              options={API_PROTOCOLS.map((id) => ({ value: id, label: PROTOCOL_NAMES[id] }))}
              ariaLabel={t("api.protocol")}
            />
          </div>
        </Tooltip>
        {tab.dirty && (
          <span className="shrink-0 text-badge text-[var(--cf-text-muted)]">{t("api.unsaved")}</span>
        )}
        <div className="relative shrink-0">
          <button
            onClick={() => void save()}
            className="flex items-center gap-1.5 rounded-md border border-[var(--cf-border)] px-2.5 py-1 text-ui text-[var(--cf-text)] hover:border-[var(--cf-accent)] hover:text-[var(--cf-accent)]"
          >
            <Save size={13} />
            {t("api.save")}
          </button>

          {savePicker && (
            <div className="absolute right-0 top-full z-50 mt-1 w-[320px] rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-3 shadow-[var(--cf-shadow)]">
              <p className="mb-2 text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]">
                {t("api.saveTo")}
              </p>
              {collections.length === 0 ? (
                <p className="text-ui text-[var(--cf-text-muted)]">{t("api.noCollections")}</p>
              ) : (
                <div className="flex flex-col gap-2">
                  <label className="flex flex-col gap-1">
                    <span className="text-badge text-[var(--cf-text-muted)]">{t("api.scope.collection")}</span>
                    <Select
                      size="sm"
                      value={savePicker.collectionId}
                      onChange={(value) => setSavePicker({ collectionId: value, folderId: "" })}
                      options={collections.map((item) => ({ value: item.id, label: item.name }))}
                      ariaLabel={t("api.scope.collection")}
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-badge text-[var(--cf-text-muted)]">{t("api.folder")}</span>
                    <Select
                      size="sm"
                      value={savePicker.folderId}
                      onChange={(value) => setSavePicker({ ...savePicker, folderId: value })}
                      options={[
                        { value: "", label: t("api.collectionRoot") },
                        ...folderOptions(folders, savePicker.collectionId),
                      ]}
                      ariaLabel={t("api.folder")}
                    />
                  </label>
                </div>
              )}
              <div className="mt-3 flex justify-end gap-2">
                <Button variant="ghost" size="sm" onClick={() => setSavePicker(null)}>
                  {t("common.cancel")}
                </Button>
                <Button variant="primary" size="sm" disabled={collections.length === 0} onClick={() => void saveToTarget()}>
                  {t("api.save")}
                </Button>
              </div>
            </div>
          )}
        </div>
      </div>

      {/* ---------- URL bar ---------- */}
      <div className="flex shrink-0 items-stretch gap-2 px-3 py-2">
        {protocol === "http" ? (
          // The colour lives on the wrapper because `Select` renders its own label span with no
          // colour of its own — it inherits, which is exactly what makes a themed verb possible.
          <div className="w-[104px] shrink-0" style={{ color: badgeColor(protocol, spec.method) }}>
            <Select
              size="sm"
              value={spec.method}
              onChange={(method) => update({ method })}
              options={HTTP_METHODS.map((method) => ({ value: method, label: method }))}
              ariaLabel={t("api.method")}
              // `h-full` rather than a matching padding: the row is `items-stretch`, so the
              // height to match is whatever the URL field resolves to, and hard-coding a padding
              // that happens to agree today would drift the moment either side is restyled.
              className="h-full font-mono font-semibold"
            />
          </div>
        ) : (
          <span
            className="flex shrink-0 items-center rounded-md border border-[var(--cf-border)] px-2.5 font-mono text-badge font-semibold"
            style={{ color: badgeColor(protocol, spec.method) }}
          >
            {badgeLabel(protocol, spec.method)}
          </span>
        )}

        <VariableInput
          value={spec.url}
          onChange={onUrlChange}
          variableContext={variableContext}
          placeholder={t(URL_PLACEHOLDERS[protocol])}
          ariaLabel={t("api.urlPlaceholder")}
          className={`flex-1 ${INPUT_SHELL}`}
          fieldClassName="px-2.5 py-1.5 text-ui"
          onPaste={(e) => {
            const text = e.clipboardData.getData("text");
            if (!looksLikeCurl(text)) return;
            // `preventDefault` only *after* the import succeeds. Doing it up front on the strength
            // of `looksLikeCurl` alone would swallow the paste whenever the parse then failed —
            // the field would sit there looking like paste was broken.
            if (importCurl(text)) e.preventDefault();
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !isStreaming && !isGrpc && spec.url.trim() !== "") {
              void runSend(false);
            }
          }}
        />

        {/* Streaming and gRPC transports are driven from their own panels, which own the
            connection lifecycle and the status they report — a second Connect button here would
            be a second source of truth for the same socket. */}
        {/* Send and send-and-download are two actions, so they are two buttons. The caret used to
            open a menu holding exactly one item — the same "menu built for N tools, shipping with
            one" shape the workspace menu was deleted for — and it cost a ref, an open flag and a
            click-outside listener to hide an action a single button can just show. */}
        {!isStreaming && !isGrpc && (
          <div className="flex shrink-0 items-center gap-1">
            {sending ? (
              // Filled square, not `X`: this stops a request that is running, it does not dismiss
              // a surface. The icon dictionary keeps the two apart.
              <Button variant="secondary" icon={StopSquare} onClick={cancelSend}>
                {t("api.cancel")}
              </Button>
            ) : (
              <>
                <Button
                  variant="primary"
                  icon={Send}
                  disabled={spec.url.trim() === ""}
                  onClick={() => void runSend(false)}
                >
                  {t("api.send")}
                </Button>
                <IconButton
                  label="api.sendAndDownload"
                  icon={Download}
                  size="md"
                  disabled={spec.url.trim() === ""}
                  onClick={() => void runSend(true)}
                />
              </>
            )}
          </div>
        )}

        {sending && (isStreaming || isGrpc) && (
          <Loader2 size={14} className="shrink-0 animate-spin self-center text-[var(--cf-text-muted)]" />
        )}
      </div>

      {/* ---------- editor + response ---------- */}
      {isStreaming ? (
        <div className="min-h-0 flex-1">
          <StreamPanel tabId={tabId} />
        </div>
      ) : isGrpc ? (
        <div className="min-h-0 flex-1">
          <GrpcPanel tabId={tabId} />
        </div>
      ) : (
        <>
          <div className="flex min-h-0 flex-1 flex-col">
            {/* Automatic activation, unlike the AI panel's strip: these panels are already built
                and switching to one costs nothing, which is exactly the condition the APG puts on
                letting selection follow focus. */}
            <Tabs
              options={panelOptions}
              activeId={panel}
              onSelect={setPanel}
              layoutId="cf-api-panel"
              label={t("api.requestSections")}
              className="cf-tab-strip shrink-0 overflow-x-auto border-y border-[var(--cf-border)] px-3 py-1"
            />

            {/* No `overflow` here: every sibling panel roots at `h-full min-h-0` and owns its own
                scrolling (Monaco in particular must be measured, not scrolled by an ancestor), so
                the panels rendered inline below bring their own scroll container instead. */}
            <div className="min-h-0 flex-1" {...tabPanelProps("cf-api-panel", panel)}>
              {panel === "params" && (
                <div className="flex h-full flex-col gap-4 overflow-auto p-3">
                  <section className="flex flex-col gap-1.5">
                    <h3 className="text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]">
                      {t("api.queryParams")}
                    </h3>
                    <KeyValueTable
                      rows={spec.params}
                      onChange={onParamsChange}
                      variableContext={variableContext}
                      allowBulkEdit
                    />
                  </section>
                  {spec.pathVars.length > 0 && (
                    <section className="flex flex-col gap-1.5">
                      <h3 className="text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]">
                        {t("api.pathVariables")}
                      </h3>
                      <KeyValueTable
                        rows={spec.pathVars}
                        onChange={(pathVars) => update({ pathVars })}
                        variableContext={variableContext}
                      />
                    </section>
                  )}
                </div>
              )}

              {panel === "auth" && <AuthPanel tabId={tabId} />}

              {panel === "headers" && (
                <div className="flex h-full flex-col gap-3 overflow-auto p-3">
                  <KeyValueTable
                    rows={spec.headers}
                    onChange={(headers) => update({ headers })}
                    variableContext={variableContext}
                    allowBulkEdit
                  />
                  {implicitHeaders.length > 0 && (
                    <div className="flex flex-col gap-1.5">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => setShowImplicit((open) => !open)}
                        tooltip={showImplicit ? t("api.hideHiddenHeaders") : t("api.showHiddenHeaders")}
                        aria-expanded={showImplicit}
                        className="self-start !text-[var(--cf-accent)]"
                      >
                        <ChevronRight
                          size={14}
                          aria-hidden
                          className={`transition-transform ${showImplicit ? "rotate-90" : ""}`}
                        />
                        {t("api.hiddenHeaders", { n: implicitHeaders.length })}
                      </Button>
                      {/* Read-only on purpose: these are supplied by the transport, and the
                          backend offers no way to suppress them — an editable row here would be a
                          control that quietly does nothing. */}
                      {showImplicit && (
                        <KeyValueTable rows={implicitHeaders} onChange={() => {}} readOnlyKeys />
                      )}
                    </div>
                  )}
                </div>
              )}

              {panel === "body" &&
                (protocol === "graphql" ? <GraphqlPanel tabId={tabId} /> : <BodyPanel tabId={tabId} />)}

              {panel === "pre" && <ScriptsPanel tabId={tabId} kind="pre" />}
              {panel === "tests" && <ScriptsPanel tabId={tabId} kind="post" />}
              {panel === "settings" && <RequestSettingsPanel tabId={tabId} />}

              {panel === "docs" && (
                <div className="h-full overflow-auto p-3">
                  <textarea
                    value={spec.description}
                    spellCheck={false}
                    placeholder={t("api.description")}
                    aria-label={t("api.description")}
                    onChange={(e) => update({ description: e.target.value })}
                    className="min-h-[200px] w-full resize-y rounded-md border border-[var(--cf-border)] bg-transparent p-2 text-ui leading-5 text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]"
                  />
                </div>
              )}
            </div>
          </div>

          <ResizeHandle
            axis="y"
            value={responseHeight}
            min={MIN_RESPONSE_HEIGHT}
            max={MAX_RESPONSE_HEIGHT}
            invert
            onChange={(height) => setSize("apiResponseHeight", height)}
            onCommit={(height) => commitSize("apiResponseHeight", height)}
          />
          <div style={{ height: responseHeight }} className="min-h-0 shrink-0">
            <ResponsePanel tabId={tabId} />
          </div>
        </>
      )}
    </div>
  );
}
