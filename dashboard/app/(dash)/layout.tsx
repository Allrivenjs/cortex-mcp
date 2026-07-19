import { redirect } from "next/navigation";
import { coreFetch, ApiError } from "@/lib/api";
import type { Me, LicenseState } from "@/lib/types";
import { logout } from "@/lib/session";
import LicenseLock from "./license-lock";

const LINKS = [
  { href: "/home", label: "Home" },
  { href: "/projects", label: "Projects" },
  { href: "/teams", label: "Teams" },
  { href: "/tokens", label: "Tokens" },
  { href: "/users", label: "Users" },
];

export default async function DashLayout({ children }: { children: React.ReactNode }) {
  let me: Me;
  try {
    me = await coreFetch<Me>("/admin/api/me");
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) redirect("/login");
    throw e;
  }

  const license = await coreFetch<LicenseState>("/admin/api/license").catch(
    () => ({ enabled: false, status: "active" }) as LicenseState,
  );
  if (license.status === "locked") {
    // A superadmin can actually fix this — send them straight to the Vendor
    // Console's License page instead of the informational tenant lock screen.
    if (me.is_superadmin) redirect("/license");
    return <LicenseLock state={license} />;
  }

  const { count: openLeaks } = await coreFetch<{ count: number }>("/admin/api/leaks/count?status=open").catch(
    () => ({ count: 0 }),
  );

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="brand">Cortex</div>
        {LINKS.map((l) => (
          <a key={l.href} className="navlink" href={l.href}>{l.label}</a>
        ))}
        <a className="navlink" href="/leaks">
          Fugas{openLeaks > 0 && <span className="badge danger" style={{ marginLeft: 6 }}>{openLeaks}</span>}
        </a>
      </aside>
      <main className="main">
        <div className="topbar">
          <span>
            <strong>{me.org}</strong> <span className="muted">· {me.role}</span>
          </span>
          <span>
            {me.is_superadmin && (
              <a href="/companies" style={{ marginRight: 14 }}>
                Vendor Console →
              </a>
            )}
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
