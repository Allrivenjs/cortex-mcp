import { redirect } from "next/navigation";
import { coreFetch, ApiError } from "@/lib/api";
import type { Me } from "@/lib/types";
import { logout } from "@/lib/session";

const LINKS = [
  { href: "/companies", label: "Companies" },
  { href: "/license", label: "License" },
];

// Vendor Console — the platform-superadmin's cross-org view. Deliberately a
// separate layout from (dash): no org name/role in the topbar (nothing here
// is scoped to one org), distinct branding, and it stays reachable even when
// the instance is licensed-and-locked (that's the whole point — see /license).
export default async function PlatformLayout({ children }: { children: React.ReactNode }) {
  let me: Me;
  try {
    me = await coreFetch<Me>("/admin/api/me");
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) redirect("/login");
    throw e;
  }
  if (!me.is_superadmin) redirect("/home");

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="brand">Cortex Vendor Console</div>
        {LINKS.map((l) => (
          <a key={l.href} className="navlink" href={l.href}>{l.label}</a>
        ))}
        <a className="navlink" href="/home">← Back to my company</a>
      </aside>
      <main className="main">
        <div className="topbar">
          <span className="muted">Platform superadmin</span>
          <span>
            {me.email}{" "}
            <form action={logout} style={{ display: "inline" }}>
              <button type="submit" className="secondary" style={{ marginLeft: 10, padding: "4px 10px" }}>
                Sign out
              </button>
            </form>
          </span>
        </div>
        {children}
      </main>
    </div>
  );
}
