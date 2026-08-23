import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      "/healthz": "http://localhost:8080",
      "/matchmaking": "http://localhost:8080",
      "/players": "http://localhost:8080",
      "/matches": "http://localhost:8080",
      "/parties": "http://localhost:8080",
      "/ws": { target: "ws://localhost:8080", ws: true },
    },
  },
});
