import { fileURLToPath } from "node:url";
import { defineConfig, loadEnv } from "vite";

export default defineConfig(({ command, mode, isPreview }) => {
  if (command === "build" || isPreview) return { base: "./" };

  const { ADMIN_PATH_PREFIX: prefix = "" } = loadEnv(
    mode,
    fileURLToPath(new URL("../", import.meta.url)),
    "ADMIN_PATH_PREFIX",
  );
  if (!/^[A-Za-z0-9_-]{32}$/.test(prefix)) {
    throw new Error("Set ADMIN_PATH_PREFIX to 32 URL-safe characters in the repository .env");
  }
  const base = `/${prefix}/`;
  const gateway = "http://127.0.0.1:8080";
  return {
    base,
    plugins: [{
      name: "console-path",
      configureServer(server) {
        server.middlewares.use((req, res, next) => {
          const pathname = req.url?.split("?", 1)[0];
          if (pathname === "/healthz" || pathname?.startsWith(base)) {
            next();
          } else if (pathname === base.slice(0, -1)) {
            res.writeHead(302, { Location: base }).end();
          } else {
            res.writeHead(404).end();
          }
        });
      },
    }],
    server: {
      proxy: {
        [`^${base}admin/api(?:/|\\?|$)`]: gateway,
        "/healthz": gateway,
      },
      headers: { "Referrer-Policy": "no-referrer" },
    },
  };
});
