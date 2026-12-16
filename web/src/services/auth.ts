export const AUTH_TOKEN_KEY = "mihombreng_auth_token";
export const AUTH_TOKEN_REQUEST_EVENT = "mihombreng:auth-token-request";

export interface AuthTokenRequestDetail {
  /** True when a previously entered/stored token was rejected. */
  rejected: boolean;
  resolve: (token: string | null) => void;
}

let pending: Promise<string | null> | null = null;

export function getAuthToken(): string | null {
  try {
    return localStorage.getItem(AUTH_TOKEN_KEY);
  } catch {
    return null;
  }
}

export function setAuthToken(token: string): void {
  try {
    localStorage.setItem(AUTH_TOKEN_KEY, token);
  } catch {
    // storage unavailable; token still used for the immediate retry
  }
}

export function clearAuthToken(): void {
  try {
    localStorage.removeItem(AUTH_TOKEN_KEY);
  } catch {
    // ignore
  }
}

/**
 * Ask the UI for an auth token. Concurrent callers share one prompt.
 * Resolves with the entered token, or null if dismissed/unavailable.
 */
export function requestAuthToken(rejected = false): Promise<string | null> {
  if (pending) return pending;
  if (typeof window === "undefined") return Promise.resolve(null);
  let resolvePending!: (token: string | null) => void;
  const promise = new Promise<string | null>((resolve) => {
    resolvePending = resolve;
  });
  pending = promise;
  const detail: AuthTokenRequestDetail = {
    rejected,
    resolve: (token) => {
      pending = null;
      resolvePending(token);
    },
  };
  window.dispatchEvent(
    new CustomEvent<AuthTokenRequestDetail>(AUTH_TOKEN_REQUEST_EVENT, { detail })
  );
  return promise;
}

/**
 * fetch() with the stored bearer token attached. On 401, prompt for a
 * token, store it, and retry once. A second 401 prompts again (wrong
 * token) and retries one final time before returning the 401 response.
 */
export async function authedFetch(
  url: string,
  init?: RequestInit
): Promise<Response> {
  const doFetch = () => {
    const token = getAuthToken();
    const headers: Record<string, string> = {
      ...((init?.headers as Record<string, string>) || {}),
    };
    if (token) headers["Authorization"] = `Bearer ${token}`;
    return fetch(url, { ...init, headers });
  };

  let res = await doFetch();
  if (res.status !== 401) return res;

  for (let attempt = 0; attempt < 2; attempt++) {
    const hadToken = Boolean(getAuthToken());
    if (hadToken) clearAuthToken();
    const entered = await requestAuthToken(hadToken || attempt > 0);
    if (!entered) return res;
    setAuthToken(entered);
    res = await doFetch();
    if (res.status !== 401) return res;
  }
  return res;
}
