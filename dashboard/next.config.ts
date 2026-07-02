import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // The dashboard is a pure BFF over the Core admin API — no static export,
  // no image optimization needs (no external images).
  // Standalone output keeps the prod Docker image small (no full node_modules).
  output: "standalone",
};

export default nextConfig;
