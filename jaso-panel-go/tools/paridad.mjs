/**
 * Paridad de contrato: la MISMA secuencia contra el MISMO jaso-rc de mentira, lanzada
 * al servidor TypeScript y al servidor Go, comparando las respuestas normalizadas.
 *
 * El riesgo de un puerto no es que falte una ruta, es que una respuesta cambie de forma
 * en un caso límite. Los tests portados cubren el comportamiento; esto cubre el contrato
 * byte a byte (cuerpo, estado y cabeceras que un cliente puede mirar).
 *
 * Se normaliza lo que es distinto por naturaleza —identificadores, códigos de
 * emparejamiento, credenciales, marcas de tiempo— y se ordenan las claves, porque Go
 * ordena las claves de un mapa y TypeScript conserva el orden de inserción.
 *
 * Uso: node paridad.mjs <urlTS> <urlGo> <urlMock>
 */

const [urlTS, urlGo, urlMock] = process.argv.slice(2);
if (!urlTS || !urlGo || !urlMock) {
  console.error("uso: node paridad.mjs <urlTS> <urlGo> <urlMock>");
  process.exit(2);
}

const PASSWORD = "prueba-de-paridad";
const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==",
  "base64",
);

// --- peticiones ---

async function pedir(ctx, metodo, ruta, opciones = {}) {
  const cabeceras = { ...(opciones.cabeceras ?? {}) };
  if (opciones.cuerpo !== undefined && !cabeceras["content-type"]) {
    cabeceras["content-type"] = "application/json";
  }
  if (opciones.credencial) cabeceras["authorization"] = `Bearer ${opciones.credencial}`;
  if (!opciones.sinCookie && ctx.cookie) cabeceras["cookie"] = ctx.cookie;

  const respuesta = await fetch(ctx.base + ruta, {
    method: metodo,
    headers: cabeceras,
    body:
      opciones.crudo !== undefined
        ? opciones.crudo
        : opciones.cuerpo !== undefined
          ? JSON.stringify(opciones.cuerpo)
          : undefined,
    redirect: "manual",
  });

  const cookie = respuesta.headers.getSetCookie?.() ?? [];
  if (opciones.guardarCookie && cookie.length > 0) {
    ctx.cookie = cookie.map((c) => c.split(";")[0]).join("; ");
  }

  const texto = await respuesta.text();
  return {
    estado: respuesta.status,
    tipo: respuesta.headers.get("content-type"),
    cuerpo: texto,
    cabeceras: {
      "retry-after": respuesta.headers.get("retry-after"),
      "www-authenticate": respuesta.headers.get("www-authenticate"),
    },
    cookies: cookie,
  };
}

// --- normalización ---

function normalizador() {
  // Los identificadores se sustituyen por el ORDEN en que aparecen: son aleatorios en
  // cada servidor, pero la secuencia de operaciones es la misma, así que el primero que
  // genera cada uno es el mismo objeto lógico.
  const vistos = new Map();

  const cadena = (valor) => {
    const uuid = valor.match(/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i);
    if (uuid) {
      const clave = valor.toLowerCase();
      if (!vistos.has(clave)) vistos.set(clave, `<id-${vistos.size + 1}>`);
      return vistos.get(clave);
    }
    // Código de emparejamiento: 8 caracteres del alfabeto sin ambigüedades.
    if (/^[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{8}$/.test(valor)) return "<codigo>";
    // Credencial del panel, sha256 de un asset y demás cadenas largas opacas.
    if (/^[A-Za-z0-9_-]{32,}$/.test(valor)) return "<credencial>";
    return valor;
  };

  const numero = (valor) =>
    Number.isInteger(valor) && valor >= 1e12 && valor < 1e13 ? "<ts>" : valor;

  const recorrer = (valor) => {
    if (typeof valor === "string") return cadena(valor);
    if (typeof valor === "number") return numero(valor);
    if (Array.isArray(valor)) return valor.map(recorrer);
    if (valor && typeof valor === "object") {
      // Las claves también pueden ser identificadores: `capabilities` va por id de
      // servidor, no por nombre.
      return Object.fromEntries(Object.entries(valor).map(([k, v]) => [cadena(k), recorrer(v)]));
    }
    return valor;
  };

  return { recorrer, texto: (t) => t.replace(/[0-9a-f-]{36}/gi, (m) => cadena(m)) };
}

function ordenar(valor) {
  if (Array.isArray(valor)) return valor.map(ordenar);
  if (valor && typeof valor === "object") {
    return Object.fromEntries(
      Object.keys(valor)
        .sort()
        .map((clave) => [clave, ordenar(valor[clave])]),
    );
  }
  return valor;
}

/** Convierte una respuesta en algo comparable entre los dos servidores. */
function canonica(respuesta, normalizar) {
  let cuerpo;
  try {
    // Se limpia después de parsear, para que el orden de las claves no importe: Go
    // ordena las de un mapa y TypeScript conserva el orden de inserción.
    cuerpo = ordenar(normalizar.recorrer(JSON.parse(respuesta.cuerpo)));
  } catch {
    // No era JSON: se compara como texto (una imagen, por ejemplo).
    cuerpo = normalizar.texto(respuesta.cuerpo);
  }

  return {
    estado: respuesta.estado,
    tipo: respuesta.tipo,
    cuerpo,
    cabeceras: respuesta.cabeceras,
    // De la cookie solo importan el nombre y los atributos: el valor es aleatorio y la
    // fecha de caducidad se escribe de dos formas distintas para decir lo mismo.
    cookies: respuesta.cookies.map((c) =>
      c
        .split(";")
        .map((parte) => parte.trim())
        // La caducidad se escribe de dos formas para decir lo mismo (`Expires` frente a
        // `Max-Age=0`), y el valor de la sesión es aleatorio: se compara el nombre y los
        // atributos, que es lo que el navegador obedece.
        .filter((parte) => !/^(expires|max-age)=/i.test(parte))
        .map((parte) => parte.replace(/=.*/, "=<valor>"))
        .sort(),
    ),
    caduca: respuesta.cookies.map((c) => /expires=|max-age=0/i.test(c)),
  };
}

// --- la secuencia ---

const layoutDeAula = (servidor) => ({
  schemaVersion: 2,
  name: "Aula 3",
  pages: [
    {
      id: "p1",
      title: "Principal",
      columns: 6,
      widgets: [
        { id: "encender", kind: "button", x: 0, y: 0, w: 1, h: 1, label: "Encender",
          ref: { serverId: servidor, deviceId: "proyector" }, command: "power_on" },
        { id: "nivel", kind: "slider", x: 1, y: 0, w: 1, h: 1, label: "Luz",
          ref: { serverId: servidor, deviceId: "luz" }, command: "level", param: "value",
          min: 0, max: 254, step: 1, display: "percent" },
        { id: "apagar-todo", kind: "macro", x: 2, y: 0, w: 1, h: 1, label: "Apagar sala",
          steps: [
            { ref: { serverId: servidor, deviceId: "proyector" }, command: "power_off" },
            { ref: { serverId: servidor, deviceId: "luz" }, command: "off" },
          ] },
        { id: "rotulo", kind: "text", x: 3, y: 0, w: 1, h: 1, text: "Aula 3", size: "title" },
      ],
    },
  ],
});

const pasos = [
  // `/health` NO existe en el servidor original: es un añadido del port (la sonda que ya
  // usa jaso-rc y que el aparato necesita para el auto-test de fábrica). Se comprueba
  // aparte, en `comprobarAnadidos`, para no contarlo como divergencia de contrato.
  ["GET /health (añadido del port)", (c) => pedir(c, "GET", "/health")],
  ["GET /api/health", (c) => pedir(c, "GET", "/api/health")],
  ["GET /api/servers sin sesión", (c) => pedir(c, "GET", "/api/servers", { sinCookie: true })],
  ["GET /api/no-existe", (c) => pedir(c, "GET", "/api/no-existe", { sinCookie: true })],
  ["GET /api/auth/login (método equivocado)", (c) => pedir(c, "GET", "/api/auth/login", { sinCookie: true })],
  ["POST /api/auth/login sin contraseña", (c) =>
    pedir(c, "POST", "/api/auth/login", { cuerpo: {}, sinCookie: true })],
  ["POST /api/auth/login contraseña incorrecta", (c) =>
    pedir(c, "POST", "/api/auth/login", { cuerpo: { password: "equivocada" }, sinCookie: true })],
  ["POST /api/auth/login correcta", (c) =>
    pedir(c, "POST", "/api/auth/login", { cuerpo: { password: PASSWORD }, guardarCookie: true, sinCookie: true })],
  ["GET /api/auth/me", (c) => pedir(c, "GET", "/api/auth/me")],
  ["GET /api/layouts (vacío)", (c) => pedir(c, "GET", "/api/layouts")],
  ["GET /api/panels (vacío)", (c) => pedir(c, "GET", "/api/panels")],
  ["GET /api/assets (vacío)", (c) => pedir(c, "GET", "/api/assets")],
  ["POST /api/servers", async (c) => {
    const r = await pedir(c, "POST", "/api/servers", {
      cuerpo: { name: "planta-1", baseUrl: c.mock, token: "token-de-prueba" },
    });
    c.ids.servidor = JSON.parse(r.cuerpo).id;
    return r;
  }],
  ["POST /api/servers sin nombre", (c) => pedir(c, "POST", "/api/servers", { cuerpo: { baseUrl: "http://x", token: "t" } })],
  ["GET /api/servers", (c) => pedir(c, "GET", "/api/servers")],
  ["GET /api/servers/{id}", (c) => pedir(c, "GET", `/api/servers/${c.ids.servidor}`)],
  ["GET /api/servers/{id} inexistente", (c) =>
    pedir(c, "GET", "/api/servers/00000000-0000-4000-8000-000000000000")],
  ["PATCH /api/servers/{id}", (c) =>
    pedir(c, "PATCH", `/api/servers/${c.ids.servidor}`, { cuerpo: { name: "planta-1-renombrada" } })],
  ["GET /api/servers/{id}/devices", (c) =>
    pedir(c, "GET", `/api/servers/${c.ids.servidor}/devices?refresh=1`)],
  ["GET /api/servers/{id}/diagnostics", (c) =>
    pedir(c, "GET", `/api/servers/${c.ids.servidor}/diagnostics`)],
  ["POST /api/layouts", async (c) => {
    const r = await pedir(c, "POST", "/api/layouts", { cuerpo: layoutDeAula(c.ids.servidor) });
    c.ids.layout = JSON.parse(r.cuerpo).id;
    return r;
  }],
  ["POST /api/layouts inválido", (c) =>
    pedir(c, "POST", "/api/layouts", { cuerpo: { schemaVersion: 2, name: "", pages: [] } })],
  ["GET /api/layouts", (c) => pedir(c, "GET", "/api/layouts")],
  ["GET /api/layouts/{id}", (c) => pedir(c, "GET", `/api/layouts/${c.ids.layout}`)],
  ["GET /api/layouts/{id}/validation", (c) =>
    pedir(c, "GET", `/api/layouts/${c.ids.layout}/validation`)],
  ["PUT /api/layouts/{id}", (c) =>
    pedir(c, "PUT", `/api/layouts/${c.ids.layout}`, { cuerpo: { ...layoutDeAula(c.ids.servidor), name: "Aula 3 bis" } })],
  ["GET /api/layouts/{id}/validation de un widget borrado", async (c) => {
    const documento = layoutDeAula(c.ids.servidor);
    documento.pages[0].widgets[0].ref = { serverId: c.ids.servidor, deviceId: "no-existe" };
    await pedir(c, "PUT", `/api/layouts/${c.ids.layout}`, { cuerpo: documento });
    return pedir(c, "GET", `/api/layouts/${c.ids.layout}/validation`);
  }],
  ["POST /api/panels", async (c) => {
    const r = await pedir(c, "POST", "/api/panels", {
      cuerpo: { name: "tablet-aula3", layoutId: c.ids.layout },
    });
    c.ids.panel = JSON.parse(r.cuerpo).id;
    return r;
  }],
  ["POST /api/panels con layout inexistente", (c) =>
    pedir(c, "POST", "/api/panels", { cuerpo: { name: "x", layoutId: "00000000-0000-4000-8000-000000000000" } })],
  ["GET /api/panels", (c) => pedir(c, "GET", "/api/panels")],
  ["POST /api/panels/{id}/pairing-code", async (c) => {
    const r = await pedir(c, "POST", `/api/panels/${c.ids.panel}/pairing-code`);
    c.ids.codigo = JSON.parse(r.cuerpo).code;
    return r;
  }],
  ["POST /api/panel/pair", async (c) => {
    const r = await pedir(c, "POST", "/api/panel/pair", { cuerpo: { code: c.ids.codigo }, sinCookie: true });
    c.credencial = JSON.parse(r.cuerpo).credential;
    return r;
  }],
  ["POST /api/panel/pair con el mismo código otra vez", (c) =>
    pedir(c, "POST", "/api/panel/pair", { cuerpo: { code: c.ids.codigo }, sinCookie: true })],
  ["POST /api/panel/pair con código inventado", (c) =>
    pedir(c, "POST", "/api/panel/pair", { cuerpo: { code: "ZZZZZZZZ" }, sinCookie: true })],
  ["GET /api/panel/me", (c) => pedir(c, "GET", "/api/panel/me", { credencial: c.credencial, sinCookie: true })],
  ["GET /api/panel/me sin credencial", (c) => pedir(c, "GET", "/api/panel/me", { sinCookie: true })],
  ["GET /api/panel/me con credencial inventada", (c) =>
    pedir(c, "GET", "/api/panel/me", { credencial: "credencial-inventada", sinCookie: true })],
  ["La cookie del editor no vale como credencial de panel", (c) =>
    pedir(c, "GET", "/api/panel/me", { cabeceras: { authorization: "Bearer " + (c.cookie ?? "") }, sinCookie: true })],
  ["POST widget de botón", (c) =>
    pedir(c, "POST", "/api/panel/widgets/encender/execute", { credencial: c.credencial, sinCookie: true })],
  ["POST widget de slider", (c) =>
    pedir(c, "POST", "/api/panel/widgets/nivel/execute",
      { cuerpo: { value: 128 }, credencial: c.credencial, sinCookie: true })],
  ["POST widget de slider fuera de rango", (c) =>
    pedir(c, "POST", "/api/panel/widgets/nivel/execute",
      { cuerpo: { value: 9999 }, credencial: c.credencial, sinCookie: true })],
  ["POST widget de macro", (c) =>
    pedir(c, "POST", "/api/panel/widgets/apagar-todo/execute", { credencial: c.credencial, sinCookie: true })],
  ["POST widget de texto (no ejecutable)", (c) =>
    pedir(c, "POST", "/api/panel/widgets/rotulo/execute", { credencial: c.credencial, sinCookie: true })],
  ["POST widget inexistente", (c) =>
    pedir(c, "POST", "/api/panel/widgets/no-existe/execute", { credencial: c.credencial, sinCookie: true })],
  ["POST /api/panel/widgets/... sin credencial", (c) =>
    pedir(c, "POST", "/api/panel/widgets/encender/execute", { sinCookie: true })],
  ["POST /api/assets (PNG)", async (c) => {
    const r = await pedir(c, "POST", "/api/assets", {
      crudo: PNG,
      cabeceras: { "content-type": "image/png", "x-asset-name": "fondo.png" },
    });
    c.ids.asset = JSON.parse(r.cuerpo).id;
    return r;
  }],
  ["POST /api/assets (mismo PNG otra vez: dedup)", (c) =>
    pedir(c, "POST", "/api/assets", {
      crudo: PNG,
      cabeceras: { "content-type": "image/png", "x-asset-name": "otro-nombre.png" },
    })],
  ["POST /api/assets tipo no admitido", (c) =>
    pedir(c, "POST", "/api/assets", { crudo: Buffer.from("no soy una imagen"), cabeceras: { "content-type": "text/plain" } })],
  ["GET /api/assets", (c) => pedir(c, "GET", "/api/assets")],
  ["GET /api/assets/{id}", (c) => pedir(c, "GET", `/api/assets/${c.ids.asset}`, { sinCookie: true })],
  ["GET /api/assets/{id} inexistente", (c) =>
    pedir(c, "GET", "/api/assets/00000000-0000-4000-8000-000000000000", { sinCookie: true })],
  ["POST /api/assets/gc", (c) => pedir(c, "POST", "/api/assets/gc")],
  ["DELETE /api/assets/{id}", (c) => pedir(c, "DELETE", `/api/assets/${c.ids.asset}`)],
  ["GET /api/assets/{id} tras borrar", (c) => pedir(c, "GET", `/api/assets/${c.ids.asset}`, { sinCookie: true })],
  ["DELETE /api/servers/{id} con un panel que lo usa", (c) =>
    pedir(c, "DELETE", `/api/servers/${c.ids.servidor}`)],
  ["POST /api/panels/{id}/revoke", (c) => pedir(c, "POST", `/api/panels/${c.ids.panel}/revoke`)],
  ["GET /api/panel/me tras revocar", (c) =>
    pedir(c, "GET", "/api/panel/me", { credencial: c.credencial, sinCookie: true })],
  ["DELETE /api/panels/{id}", (c) => pedir(c, "DELETE", `/api/panels/${c.ids.panel}`)],
  ["DELETE /api/layouts/{id}", (c) => pedir(c, "DELETE", `/api/layouts/${c.ids.layout}`)],
  ["DELETE /api/servers/{id}", (c) => pedir(c, "DELETE", `/api/servers/${c.ids.servidor}`)],
  ["POST /api/auth/logout", (c) => pedir(c, "POST", "/api/auth/logout")],
  ["GET /api/auth/me tras salir", (c) => pedir(c, "GET", "/api/auth/me")],
];

// --- ejecución ---

async function ejecutar(base) {
  const ctx = { base, mock: urlMock, cookie: null, credencial: null, ids: {} };
  const normalizar = normalizador();
  const registros = [];

  for (const [nombre, paso] of pasos) {
    let respuesta;
    try {
      respuesta = await paso(ctx);
    } catch (error) {
      registros.push([nombre, { error: String(error) }]);
      continue;
    }
    registros.push([nombre, canonica(respuesta, normalizar)]);
  }

  // Lo que cada servidor MANDÓ al jaso-rc de mentira: el contrato de salida también cuenta.
  try {
    const estadisticas = await fetch(`${urlMock}/__mock/stats`);
    registros.push(["jaso-rc: peticiones recibidas", { estado: 200, cuerpo: ordenar(await estadisticas.json()) }]);
  } catch (error) {
    registros.push(["jaso-rc: peticiones recibidas", { error: String(error) }]);
  }

  return registros;
}

async function prepararMock() {
  const dispositivos = [
    { id: "proyector", driver: "pjlink", host: "192.168.1.50", port: 4352,
      commands: ["power_on", "power_off"], status: { power: "on", lamp: "1200 1" } },
    { id: "luz", driver: "dali-load", host: "", port: 0,
      commands: ["on", "off", "level"], status: { level: 200 } },
  ];
  const respuesta = await fetch(`${urlMock}/__mock/devices`, {
    method: "PUT",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(dispositivos),
  });
  if (!respuesta.ok) throw new Error(`el mock no aceptó los equipos: ${respuesta.status}`);
}

await prepararMock();
await fetch(`${urlMock}/__mock/stats/reset`, { method: "POST" });

const deTS = await ejecutar(urlTS);
await fetch(`${urlMock}/__mock/stats/reset`, { method: "POST" });
const deGo = await ejecutar(urlGo);

// --- comparación ---

const texto = (valor) => JSON.stringify(valor);
let iguales = 0;
const diferencias = [];
const deTexto = [];

const ANADIDOS = new Set(["GET /health (añadido del port)"]);

for (let i = 0; i < pasos.length; i++) {
  const [nombre] = pasos[i];
  const a = deTS[i][1];
  const b = deGo[i][1];
  if (ANADIDOS.has(nombre)) continue;
  if (texto(a) === texto(b)) {
    iguales++;
    continue;
  }

  // Un mensaje de validación redactado distinto no es una divergencia de contrato: el
  // estado, la forma y todo lo demás son iguales. Se listan aparte para poder
  // revisarlos, en vez de mezclarlos con lo que sí rompería a un cliente.
  const sinError = (cuerpo) => {
    if (!cuerpo || typeof cuerpo !== "object" || Array.isArray(cuerpo)) return cuerpo;
    const { error: _, ...resto } = cuerpo;
    return resto;
  };
  const soloMensaje =
    texto({ ...a, cuerpo: undefined }) === texto({ ...b, cuerpo: undefined }) &&
    texto(sinError(a.cuerpo)) === texto(sinError(b.cuerpo)) &&
    typeof a.cuerpo?.error === "string" &&
    typeof b.cuerpo?.error === "string";

  if (soloMensaje) {
    deTexto.push({ nombre, ts: a.cuerpo, go: b.cuerpo });
    continue;
  }
  diferencias.push({ nombre, ts: a, go: b });
}

// --- lo que el port añade a propósito ---
//
// No se compara contra el original porque allí no existe; se comprueba que hace lo que
// el aparato espera de él.
const anadidos = [];
{
  const indice = pasos.findIndex(([nombre]) => ANADIDOS.has(nombre));
  const [nombre] = pasos[indice];
  const ts = deTS[indice][1];
  const go = deGo[indice][1];
  const bien = ts.estado === 404 && go.estado === 200 && go.cuerpo?.ok === true && go.cuerpo?.service === "jaso-panel";
  anadidos.push({ nombre, bien, ts: ts.estado, go: go.estado, cuerpo: go.cuerpo });
}

// La última entrada es el recuento del mock.
const statsTS = deTS[deTS.length - 1][1];
const statsGo = deGo[deGo.length - 1][1];
const statsIguales = texto(statsTS) === texto(statsGo);
if (!statsIguales) diferencias.push({ nombre: "jaso-rc: peticiones recibidas", ts: statsTS, go: statsGo });

console.log(`pasos idénticos: ${iguales}/${pasos.length}`);
console.log(`peticiones a jaso-rc idénticas: ${statsIguales ? "sí" : "NO"}`);
console.log("");

if (anadidos.length > 0) {
  console.log("--- añadidos del port (no existen en el original) ---");
  for (const anadido of anadidos) {
    console.log(`  ${anadido.bien ? "OK  " : "FALLO"} ${anadido.nombre}: TS ${anadido.ts} · Go ${anadido.go} ${JSON.stringify(anadido.cuerpo)}`);
  }
  console.log("");
}

for (const diferencia of diferencias) {
  console.log(`### ${diferencia.nombre}`);
  console.log(`  TS: ${texto(diferencia.ts).slice(0, 600)}`);
  console.log(`  Go: ${texto(diferencia.go).slice(0, 600)}`);
  console.log("");
}

if (deTexto.length > 0) {
  console.log(`--- diferencias solo de redacción (mismo estado y misma forma): ${deTexto.length} ---`);
  for (const diferencia of deTexto) {
    console.log(`  ${diferencia.nombre}`);
    console.log(`    TS: ${texto(diferencia.ts)}`);
    console.log(`    Go: ${texto(diferencia.go)}`);
  }
  console.log("");
}

if (diferencias.length > 0 || anadidos.some((a) => !a.bien)) {
  console.log(`${diferencias.length} DIFERENCIAS DE CONTRATO`);
  process.exit(1);
}
console.log(`PARIDAD DE CONTRATO (${iguales}/${pasos.length} pasos idénticos, ${deTexto.length} de redacción)`);
