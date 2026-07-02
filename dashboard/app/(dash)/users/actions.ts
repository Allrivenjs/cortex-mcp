"use server";

import { revalidatePath } from "next/cache";
import { coreFetch } from "@/lib/api";

export async function createUser(formData: FormData) {
  const email = String(formData.get("email") ?? "").trim();
  const password = String(formData.get("password") ?? "");
  const name = String(formData.get("name") ?? "");
  const role = String(formData.get("role") ?? "member");
  if (!email || !password) return;
  await coreFetch("/admin/api/users", {
    method: "POST",
    body: JSON.stringify({ email, password, name, role }),
  });
  revalidatePath("/users");
}

export async function disableUser(formData: FormData) {
  const email = String(formData.get("email") ?? "");
  if (!email) return;
  await coreFetch(`/admin/api/users/${encodeURIComponent(email)}/disable`, { method: "POST" });
  revalidatePath("/users");
}
