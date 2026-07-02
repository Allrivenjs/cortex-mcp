"use server";

import { revalidatePath } from "next/cache";
import { coreFetch } from "@/lib/api";

export async function createToken(
  _prev: { token?: string; error?: string },
  formData: FormData,
): Promise<{ token?: string; error?: string }> {
  const team = String(formData.get("team") ?? "");
  const role = String(formData.get("role") ?? "read");
  const label = String(formData.get("label") ?? "");
  try {
    const res = await coreFetch<{ token: string }>("/admin/api/tokens", {
      method: "POST",
      body: JSON.stringify({ team, role, label }),
    });
    revalidatePath("/tokens");
    return { token: res.token };
  } catch {
    return { error: "Failed to create token." };
  }
}

export async function revokeToken(formData: FormData) {
  const id = String(formData.get("id") ?? "");
  if (!id) return;
  await coreFetch(`/admin/api/tokens/${encodeURIComponent(id)}`, { method: "DELETE" });
  revalidatePath("/tokens");
}
