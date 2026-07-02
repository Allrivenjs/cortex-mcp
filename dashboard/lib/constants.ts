// No `next/headers` or other server-only imports here: this file is also
// imported by middleware.ts, which runs on the edge runtime.
export const SESSION_COOKIE = "cortex_session";
export const CORE_URL = process.env.CORTEX_CORE_URL ?? "http://127.0.0.1:8742";
