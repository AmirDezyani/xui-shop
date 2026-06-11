import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Dev workflow: `go run ./cmd/xui-seller --mode=api` serves the API on
// 127.0.0.1:8080; `npm run dev` proxies /api there so the HttpOnly
// session cookie stays same-origin.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: {
      "/api": "http://127.0.0.1:8080",
    },
  },
});
