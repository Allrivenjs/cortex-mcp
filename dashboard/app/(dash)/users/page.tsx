import { coreFetch, ApiError } from "@/lib/api";
import type { User } from "@/lib/types";
import { createUser, disableUser } from "./actions";

export default async function UsersPage() {
  let users: User[] = [];
  let forbidden = false;
  try {
    ({ users } = await coreFetch<{ users: User[] }>("/admin/api/users"));
  } catch (e) {
    if (e instanceof ApiError && e.status === 403) forbidden = true;
    else throw e;
  }

  if (forbidden) {
    return (
      <div>
        <h1>Users</h1>
        <p className="muted">Only org admins can manage users.</p>
      </div>
    );
  }

  return (
    <div>
      <h1>Users</h1>

      <div className="card">
        <h2>New user</h2>
        <form action={createUser} className="formrow">
          <input name="email" type="email" placeholder="user@company.com" required />
          <input name="name" placeholder="Name (optional)" />
          <input name="password" type="password" placeholder="Temporary password" required />
          <select name="role" defaultValue="member">
            <option value="member">member</option>
            <option value="admin">admin</option>
            <option value="owner">owner</option>
          </select>
          <button type="submit">Create</button>
        </form>
      </div>

      <div className="card">
        <table>
          <thead><tr><th>Email</th><th>Name</th><th>Role</th><th>Status</th><th>Created</th><th></th></tr></thead>
          <tbody>
            {users.length === 0 && <tr><td colSpan={6} className="muted">No users yet.</td></tr>}
            {users.map((u) => (
              <tr key={u.id}>
                <td>{u.email}</td>
                <td className="muted">{u.name || "—"}</td>
                <td><span className="badge">{u.role}</span></td>
                <td><span className={`badge ${u.disabled ? "danger" : "ok"}`}>{u.disabled ? "disabled" : "active"}</span></td>
                <td className="muted">{new Date(u.created_at).toLocaleDateString()}</td>
                <td>
                  {!u.disabled && (
                    <form action={disableUser}>
                      <input type="hidden" name="email" value={u.email} />
                      <button type="submit" className="danger" style={{ padding: "3px 10px" }}>Disable</button>
                    </form>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
