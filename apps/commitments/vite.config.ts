import { fileURLToPath } from "node:url";
import { env } from "node:process";
import { join } from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const coreTarget = env.BHG_CORE_TARGET ?? "http://127.0.0.1:8787";
const parsedCoreTarget = new URL(coreTarget);
const corePort = Number(parsedCoreTarget.port);
if (
  parsedCoreTarget.protocol !== "http:" ||
  parsedCoreTarget.hostname !== "127.0.0.1" ||
  !parsedCoreTarget.port ||
  !Number.isInteger(corePort) ||
  corePort < 1 ||
  corePort > 65535 ||
  parsedCoreTarget.username ||
  parsedCoreTarget.password ||
  parsedCoreTarget.pathname !== "/" ||
  parsedCoreTarget.search ||
  parsedCoreTarget.hash
) {
  throw new Error("BHG_CORE_TARGET must be an http URL on 127.0.0.1 with a valid explicit port");
}

const optimizerCacheDir = (() => {
  if (env.BHG_BUILD_SCOPE_ACTIVE !== "1") return undefined;
  const tempRoot = env.TEMP?.trim();
  if (!tempRoot) {
    throw new Error("BHG_BUILD_SCOPE_ACTIVE=1 requires TEMP for the per-run Vite optimizer cache");
  }
  return join(tempRoot, "vite-optimizer-cache", "commitments");
})();
export default defineConfig({
  ...(optimizerCacheDir ? { cacheDir: optimizerCacheDir } : {}),
  plugins: [react()],
  base: "./",
  envDir: false,
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: {
      "/healthz": {
        target: coreTarget,
        changeOrigin: true,
      },
      "/api": {
        target: coreTarget,
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: fileURLToPath(new URL("../../internal/experience/ui/static/commitments", import.meta.url)),
    emptyOutDir: true,
  },
});
