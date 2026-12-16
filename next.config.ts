import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  experimental: { goRoutes: true },
  allowedDevOrigins: ["127.0.0.1"],
  outputFileTracingIncludes: {
    "/api/**/*": ["./backend/source/comp.sql", "./backend/source/vul.sql"],
  },
};

export default nextConfig;
