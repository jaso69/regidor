import { hashPassword } from "../auth/password.js";
import { loadConfig } from "../config.js";
import { openDatabase } from "../db/index.js";
import { ADMIN_PASSWORD_HASH, setSetting } from "../settings.js";

/**
 * Fija la contraseña del editor. Se lee **sin eco** para que no quede en el historial
 * del shell ni en la lista de procesos, como hace `jaso-rc -gen-password`.
 * Si la entrada no es un terminal, se toma de stdin (`echo secreto | npm run admin:password`).
 */
const password = process.stdin.isTTY
  ? await promptTwice()
  : (await readAll()).replace(/\r?\n$/, "");

if (password.length < 8) {
  console.error("La contraseña debe tener al menos 8 caracteres.");
  process.exit(1);
}

const config = loadConfig();
const db = openDatabase(config.dbPath);
setSetting(db, ADMIN_PASSWORD_HASH, await hashPassword(password));
db.close();

console.log("Contraseña de administrador actualizada.");

async function promptTwice(): Promise<string> {
  const first = await promptHidden("Contraseña nueva: ");
  const second = await promptHidden("Repítela: ");
  if (first !== second) {
    console.error("Las contraseñas no coinciden.");
    process.exit(1);
  }
  return first;
}

function promptHidden(prompt: string): Promise<string> {
  return new Promise((resolve, reject) => {
    process.stdout.write(prompt);
    process.stdin.setRawMode(true);
    process.stdin.resume();
    process.stdin.setEncoding("utf8");

    let value = "";
    const onData = (chunk: string) => {
      for (const char of chunk) {
        switch (char) {
          case "\n":
          case "\r":
          case "\u0004": // Ctrl-D
            cleanup();
            process.stdout.write("\n");
            resolve(value);
            return;
          case "\u0003": // Ctrl-C
            cleanup();
            process.stdout.write("\n");
            reject(new Error("cancelado"));
            return;
          case "\u007f": // retroceso
          case "\b":
            value = value.slice(0, -1);
            break;
          default:
            value += char;
        }
      }
    };

    const cleanup = () => {
      process.stdin.setRawMode(false);
      process.stdin.pause();
      process.stdin.off("data", onData);
    };

    process.stdin.on("data", onData);
  });
}

async function readAll(): Promise<string> {
  const chunks: Buffer[] = [];
  for await (const chunk of process.stdin) chunks.push(chunk as Buffer);
  return Buffer.concat(chunks).toString("utf8");
}
