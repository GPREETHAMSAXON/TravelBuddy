// API access for the admin console: the generated types (schema.d.ts, from
// the OpenAPI spec), sign-in state, and token refresh.
//
// Tokens: the access token lives in memory only. The refresh token is kept in
// sessionStorage so a reload keeps you signed in, and it disappears when the
// tab closes. Refresh is single-flight: two parallel refreshes with the same
// token would look like token theft and sign the account out everywhere.
import createClient, { type Middleware } from "openapi-fetch";
import type { components, paths } from "./schema";

export type Schemas = components["schemas"];

export type Problem = { type?: string; title?: string; status?: number; detail?: string; errors?: { field: string; message: string }[] };

/** The last part of a problem's type URL, e.g. "mfa-required". */
export function problemCode(p: unknown): string {
  const t = (p as Problem | undefined)?.type ?? "";
  return t.substring(t.lastIndexOf("/") + 1);
}

export function problemText(p: unknown): string {
  const pr = p as Problem | undefined;
  if (!pr) return "Something went wrong.";
  if (pr.errors?.length) return pr.errors.map((e) => `${e.field}: ${e.message}`).join("; ");
  return pr.detail || pr.title || "Something went wrong.";
}

const REFRESH_KEY = "tb.admin.refresh";
let accessToken = "";
let refreshing: Promise<boolean> | null = null;
let baseUrl = "";
const listeners = new Set<() => void>();

export function onSignOut(fn: () => void) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export async function loadConfig(): Promise<void> {
  const res = await fetch("/config.json", { cache: "no-store" });
  const cfg = (await res.json()) as { apiBaseUrl: string };
  baseUrl = cfg.apiBaseUrl.replace(/\/$/, "");
}

export function apiBase() {
  return baseUrl;
}

export function hasSession() {
  return accessToken !== "" || sessionStorage.getItem(REFRESH_KEY) !== null;
}

export function setTokens(access: string, refresh: string) {
  accessToken = access;
  sessionStorage.setItem(REFRESH_KEY, refresh);
}

export function signOut() {
  const refresh = sessionStorage.getItem(REFRESH_KEY);
  accessToken = "";
  sessionStorage.removeItem(REFRESH_KEY);
  if (refresh) {
    void fetch(`${baseUrl}/v1/auth/logout`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ refreshToken: refresh }),
    });
  }
  listeners.forEach((fn) => fn());
}

/** Gets a new token pair; returns false (and signs out) when that fails. */
export function refresh(): Promise<boolean> {
  if (refreshing) return refreshing;
  const token = sessionStorage.getItem(REFRESH_KEY);
  if (!token) return Promise.resolve(false);
  refreshing = (async () => {
    try {
      const res = await fetch(`${baseUrl}/v1/auth/refresh`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ refreshToken: token }),
      });
      if (!res.ok) {
        signOut();
        return false;
      }
      const body = (await res.json()) as Schemas["AuthResponse"];
      setTokens(body.accessToken, body.refreshToken);
      return true;
    } finally {
      refreshing = null;
    }
  })();
  return refreshing;
}

// A copy of each request before it is sent, so a 401 can be retried once
// (a sent request's body can't be read again).
const copies = new WeakMap<Request, Request>();

const auth: Middleware = {
  async onRequest({ request }) {
    if (!accessToken && sessionStorage.getItem(REFRESH_KEY)) await refresh();
    if (accessToken) request.headers.set("Authorization", `Bearer ${accessToken}`);
    request.headers.set("Accept-Language", "en");
    copies.set(request, request.clone());
    return request;
  },
  async onResponse({ request, response }) {
    if (response.status !== 401 || request.url.endsWith("/v1/auth/refresh") || request.url.endsWith("/v1/auth/login")) {
      return response;
    }
    // One retry with a fresh access token.
    if (!(await refresh())) return response;
    const retry = copies.get(request);
    if (!retry) return response;
    retry.headers.set("Authorization", `Bearer ${accessToken}`);
    return fetch(retry);
  },
};

let client: ReturnType<typeof createClient<paths>> | null = null;

/** The typed API client. Call loadConfig() first. */
export function api() {
  if (!client) {
    client = createClient<paths>({ baseUrl });
    client.use(auth);
  }
  return client;
}

export function fmtTime(iso?: string | null): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("en-IN", { timeZone: "Asia/Kolkata", dateStyle: "medium", timeStyle: "short" });
}

export function rupees(paise?: number | null): string {
  if (paise == null) return "—";
  return "₹" + (paise / 100).toLocaleString("en-IN", { maximumFractionDigits: 2 });
}
