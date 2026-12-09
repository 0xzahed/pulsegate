export const API_URL = (process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081").replace(/\/$/, "");
export const GATEWAY_URL = (process.env.NEXT_PUBLIC_GATEWAY_URL || "http://localhost:8080").replace(/\/$/, "");

const TOKEN_KEY = "pulsegate.token";

export function getToken(): string | null {
  if (typeof window === "undefined") return null;
  const raw = window.localStorage.getItem(TOKEN_KEY);
  if (!raw) return null;
  try {
    const { token, expires_at } = JSON.parse(raw) as { token: string; expires_at: string };
    if (new Date(expires_at).getTime() < Date.now() + 60_000) {
      window.localStorage.removeItem(TOKEN_KEY);
      return null;
    }
    return token;
  } catch {
    window.localStorage.removeItem(TOKEN_KEY);
    return null;
  }
}

export function setToken(token: string, expiresAt: string) {
  window.localStorage.setItem(TOKEN_KEY, JSON.stringify({ token, expires_at: expiresAt }));
}

export function clearToken() {
  window.localStorage.removeItem(TOKEN_KEY);
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

export async function api<T>(path: string, init: RequestInit & { json?: unknown } = {}): Promise<T> {
  const headers = new Headers(init.headers);
  const token = getToken();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  let body = init.body;
  if (init.json !== undefined) {
    headers.set("Content-Type", "application/json");
    body = JSON.stringify(init.json);
  }
  let res: Response;
  try {
    res = await fetch(`${API_URL}/api/v1${path}`, { ...init, headers, body, cache: "no-store" });
  } catch {
    throw new ApiError(0, "network", "Cannot reach the PulseGate API. Is it running?");
  }
  if (res.status === 401 && path !== "/auth/login") {
    clearToken();
    if (typeof window !== "undefined" && window.location.pathname.startsWith("/dashboard")) {
      window.location.href = `/login?next=${encodeURIComponent(window.location.pathname)}`;
    }
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    const err = data?.error ?? {};
    throw new ApiError(res.status, err.code ?? "error", err.message ?? `Request failed (${res.status})`);
  }
  return data as T;
}

export function wsURL(): string | null {
  const token = getToken();
  if (!token) return null;
  return `${API_URL.replace(/^http/, "ws")}/api/v1/ws?token=${encodeURIComponent(token)}`;
}
