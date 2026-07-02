"use client";

import { useActionState } from "react";
import { login } from "@/lib/session";

export default function LoginForm() {
  const [state, formAction, pending] = useActionState(login, {});

  return (
    <form action={formAction}>
      <input name="email" type="email" placeholder="you@company.com" required autoFocus />
      <input name="password" type="password" placeholder="Password" required />
      {state?.error && <p className="error">{state.error}</p>}
      <button type="submit" disabled={pending}>{pending ? "Signing in…" : "Sign in"}</button>
    </form>
  );
}
