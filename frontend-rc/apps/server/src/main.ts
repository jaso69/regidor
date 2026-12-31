import { buildApp, buildDeps } from "./app.js";
import { loadConfig } from "./config.js";
import { openDatabase } from "./db/index.js";
import { ADMIN_PASSWORD_HASH, getSetting } from "./settings.js";

const config = loadConfig();
const db = openDatabase(config.dbPath);
const app = await buildApp(buildDeps(db, config));

if (!getSetting(db, ADMIN_PASSWORD_HASH)) {
  app.log.warn("sin contraseña de administrador: el editor no aceptará ningún login");
  app.log.warn("configúrala con: npm run admin:password -w @jaso-panel/server");
}

await app.listen({ host: config.host, port: config.port });

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    void app.close().then(() => {
      db.close();
      process.exit(0);
    });
  });
}
