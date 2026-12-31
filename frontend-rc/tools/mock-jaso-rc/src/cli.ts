import { MockJasoRc } from "./index.js";

const port = Number(process.env["PORT"] ?? 9080);
const mock = new MockJasoRc({
  token: process.env["MOCK_TOKEN"] ?? "token-de-prueba",
  readonlyToken: process.env["MOCK_READONLY_TOKEN"] ?? "token-solo-lectura",
});

await mock.listen(port);

console.log(`mock jaso-rc escuchando en ${mock.baseUrl}`);
console.log(`  token completo:     ${mock.token}`);
console.log(`  token solo lectura: ${mock.readonlyToken}`);
console.log(`  control:            ${mock.baseUrl}/__mock/stats`);

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    void mock.close().then(() => process.exit(0));
  });
}
