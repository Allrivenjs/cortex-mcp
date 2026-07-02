"use server";

import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { coreFetch, loginRequest } from "./api";
import { SESSION_COOKIE } from "./constants";

export async function login(_prevState: unknown, formData: FormData): Promise<{ error?: string }> {
  const email = String(formData.get("email") ?? "").trim();
  const password = String(formData.get("password") ?? "");
  if (!email || !password) return { error: "Email and password are required." };

  const result = await loginRequest(email, password).catch(() => null);
  if (!result) return { error: "Invalid credentials." };

  const jar = await cookies();
  jar.set(SESSION_COOKIE, result.token, {
    httpOnly: true,
    sameSite: "lax",
    path: "/",
    secure: process.env.NODE_ENV === "production",
    maxAge: 60 * 60 * 24 * 30,
  });
  redirect("/home");
}

export async function logout() {
  await coreFetch("/admin/api/logout", { method: "POST" }).catch(() => undefined);
  const jar = await cookies();
  jar.delete(SESSION_COOKIE);
  redirect("/login");
}
