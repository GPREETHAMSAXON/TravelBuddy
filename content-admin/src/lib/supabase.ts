/**
 * Sign-in for the panel, against the TravelBuddy backend.
 *
 * Upstream this file created a Supabase client. Here the panel's server is
 * the TravelBuddy Go API (/v1/panel/*), so this module keeps the same export
 * (`supabase`, with the few `auth` calls App.tsx and AuthScreen.tsx make)
 * and implements them with the backend's admin sign-in: email + password,
 * then a code from an authenticator app (admins always need the second
 * step). Everything else in the panel is unchanged.
 *
 * The API is on the same site as the panel (/v1 is proxied), unless
 * VITE_API_BASE_URL says otherwise, e.g. http://localhost:8080 in dev.
 */
import type { Session } from '@supabase/supabase-js';

export const apiBaseUrl = ((import.meta.env.VITE_API_BASE_URL as string | undefined) ?? '').trim().replace(/\/$/, '');

/** Kept for code that still reads them; the panel no longer talks to Supabase. */
export const supabaseUrl = apiBaseUrl;
export const supabaseKey = '';

const REFRESH_KEY = 'tb.panel.refresh';

interface ApiUser {
  id: string;
  email: string | null;
  displayName: string;
  roles: string[];
}

interface AuthResponse {
  accessToken: string;
  refreshToken: string;
  user: ApiUser;
}

let accessToken = '';
let user: ApiUser | null = null;
let refreshing: Promise<boolean> | null = null;
type Listener = (event: string, session: Session | null) => void;
const listeners = new Set<Listener>();

function sessionOf(): Session | null {
  if (!accessToken || !user) return null;
  return {
    access_token: accessToken,
    user: {
      id: user.id,
      email: user.email ?? undefined,
      app_metadata: { role: user.roles.includes('admin') ? 'admin' : undefined },
      user_metadata: { full_name: user.displayName },
    },
  } as unknown as Session;
}

function emit(event: string) {
  const s = sessionOf();
  listeners.forEach((fn) => fn(event, s));
}

async function call<T>(method: string, path: string, body?: unknown, token = accessToken): Promise<T> {
  const response = await fetch(`${apiBaseUrl}${path}`, {
    method,
    headers: {
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const payload = await response.json().catch(() => null);
  if (!response.ok) {
    const message = payload?.detail || payload?.title || payload?.error?.message || `Sign-in failed (${response.status}).`;
    const code = String(payload?.type ?? '').split('/').pop() || payload?.error?.code || '';
    throw Object.assign(new Error(message), { status: response.status, code });
  }
  return payload as T;
}

function keep(auth: AuthResponse) {
  accessToken = auth.accessToken;
  user = auth.user;
  localStorage.setItem(REFRESH_KEY, auth.refreshToken);
}

/** A new token pair from the saved refresh token. False when signed out. */
export function refreshTokens(): Promise<boolean> {
  if (refreshing) return refreshing;
  const token = localStorage.getItem(REFRESH_KEY);
  if (!token) return Promise.resolve(false);
  refreshing = (async () => {
    try {
      keep(await call<AuthResponse>('POST', '/v1/auth/refresh', { refreshToken: token }, ''));
      return true;
    } catch (error) {
      if ((error as { status?: number }).status === 401 || (error as { status?: number }).status === 400) {
        clear();
      }
      return false;
    } finally {
      refreshing = null;
    }
  })();
  return refreshing;
}

function clear() {
  accessToken = '';
  user = null;
  localStorage.removeItem(REFRESH_KEY);
}

/** The current access token, refreshed first if there is none yet. */
export async function accessTokenNow(): Promise<string> {
  if (!accessToken) await refreshTokens();
  return accessToken;
}

interface MfaStatus {
  enabled: boolean;
  verifiedForSession: boolean;
}

/** The authenticator step after the password. */
export const mfa = {
  status: () => call<MfaStatus>('GET', '/v1/me/mfa'),
  /** First time: a secret to add to the authenticator app. */
  start: () => call<{ secret: string; otpauthUrl: string }>('POST', '/v1/me/mfa/totp', {}),
  confirm: (code: string) => call<{ recoveryCodes: string[] }>('POST', '/v1/me/mfa/totp/confirm', { code }),
  verify: (code: string) => call<unknown>('POST', '/v1/auth/mfa/verify', { code }),
  /** After the code: a token that carries the second factor, and the panel opens. */
  async finish() {
    await refreshTokens();
    emit('SIGNED_IN');
  },
};

type Result = { data: { session: Session | null }; error: { message: string; code?: string } | null };

export const supabase = {
  auth: {
    onAuthStateChange(fn: Listener) {
      listeners.add(fn);
      // Like Supabase: first the stored session, then every change.
      void (async () => {
        const ok = localStorage.getItem(REFRESH_KEY) ? await refreshTokens() : false;
        let s = ok ? sessionOf() : null;
        if (s) {
          // A session without the second factor isn't usable for the panel yet.
          try {
            const st = await mfa.status();
            if (!st.verifiedForSession) s = null;
          } catch {
            s = null;
          }
        }
        fn('INITIAL_SESSION', s);
      })();
      return { data: { subscription: { unsubscribe: () => { listeners.delete(fn); } } } };
    },

    /**
     * Email and password. On success the error is {code: 'mfa_code'} (enter
     * the authenticator code) or {code: 'mfa_enrol'} (set it up first); the
     * session opens after mfa.verify / mfa.confirm and mfa.finish.
     */
    async signInWithPassword({ email, password }: { email: string; password: string }): Promise<Result> {
      try {
        const auth = await call<AuthResponse>('POST', '/v1/auth/login', { email, password }, '');
        if (!auth.user.roles.includes('admin')) {
          return { data: { session: null }, error: { message: 'This account is not a TravelBuddy admin.' } };
        }
        keep(auth);
        const st = await mfa.status();
        if (st.enabled && st.verifiedForSession) {
          await mfa.finish();
          return { data: { session: sessionOf() }, error: null };
        }
        return {
          data: { session: null },
          error: st.enabled
            ? { message: 'Enter the code from your authenticator app.', code: 'mfa_code' }
            : { message: 'Set up your authenticator app to finish signing in.', code: 'mfa_enrol' },
        };
      } catch (error) {
        return { data: { session: null }, error: { message: (error as Error).message } };
      }
    },

    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    async signUp(_details?: unknown): Promise<Result> {
      return {
        data: { session: null },
        error: { message: 'Create your account in the TravelBuddy app, then ask an admin to give it access.' },
      };
    },

    async signOut() {
      const token = localStorage.getItem(REFRESH_KEY);
      clear();
      if (token) void call('POST', '/v1/auth/logout', { refreshToken: token }, '').catch(() => undefined);
      emit('SIGNED_OUT');
      return { error: null };
    },

    async refreshSession() {
      await refreshTokens();
      emit('TOKEN_REFRESHED');
      return { data: { session: sessionOf() }, error: null };
    },

    async getSession() {
      if (!accessToken) await refreshTokens();
      return { data: { session: sessionOf() }, error: null };
    },
  },
};
