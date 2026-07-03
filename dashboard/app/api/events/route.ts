import { cookies } from "next/headers";
import { CORE_URL, SESSION_COOKIE } from "@/lib/constants";

// Same-origin SSE proxy: browser EventSource can't set an Authorization
// header, so this route reads the session cookie server-side and forwards it
// as a bearer token to the Core's /admin/api/events, streaming the response
// straight through to the browser.
export async function GET() {
  const jar = await cookies();
  const token = jar.get(SESSION_COOKIE)?.value;
  if (!token) return new Response("unauthorized", { status: 401 });

  const upstream = await fetch(`${CORE_URL}/admin/api/events`, {
    headers: { Authorization: `Bearer ${token}` },
    cache: "no-store",
  });
  if (!upstream.ok || !upstream.body) {
    return new Response("upstream unavailable", { status: 502 });
  }

  return new Response(upstream.body, {
    headers: {
      "Content-Type": "text/event-stream",
      "Cache-Control": "no-cache",
      Connection: "keep-alive",
      "X-Accel-Buffering": "no",
    },
  });
}
