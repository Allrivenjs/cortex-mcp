import { cookies } from "next/headers";
import { CORE_URL, SESSION_COOKIE } from "./constants";

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

// coreFetch is the ONLY thing in the dashboard that talks to the Core admin
// API. It runs server-side (Server Component / Server Action), reads the
// session cookie, and forwards it as a bearer token — browsers never see the
// Core's origin or the raw session value beyond the httpOnly cookie.
export async function coreFetch<T>(path: string, opts: RequestInit = {}): Promise<T> {
  const jar = await cookies();
  const token = jar.get(SESSION_COOKIE)?.value;
  const res = await fetch(`${CORE_URL}${path}`, {
    ...opts,
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...opts.headers,
    },
    cache: "no-store",
  });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new ApiError(res.status, body || res.statusText);
  }
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

export async function loginRequest(email: string, password: string) {
  const res = await fetch(`${CORE_URL}/admin/api/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
    cache: "no-store",
  });
  if (!res.ok) throw new ApiError(res.status, "invalid credentials");
  return res.json() as Promise<{ token: string }>;
}
