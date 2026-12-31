// Verifica la interfaz React contra el servidor Go de verdad: un navegador real carga
// el build servido por el binario, espera a que asiente y se le pregunta qué quedó
// pintado en el DOM.
//
// Vía WebDriver BiDi (Firefox headless): la captura de pantalla se toma en el evento
// `load`, antes de que la aplicación resuelva su primera petición a la API, así que no
// sirve para comprobar a qué pantalla se llega.
//
// Uso: node ui.mjs <puertoCDP> <urlBase>   (JASO_PANEL_ADMIN_PASSWORD, si no la de prueba)
//
// Lo lanza `tools/ui.sh`, que es quien levanta el servidor y el navegador.

const puerto = process.argv[2] ?? "9222";
const base = process.argv[3] ?? "http://127.0.0.1:8199";
const PASSWORD = process.env.JASO_PANEL_ADMIN_PASSWORD ?? "prueba-de-paridad";

const dormir = (ms) => new Promise((listo) => setTimeout(listo, ms));

const fallos = [];
function comprobar(que, condicion, detalle = "") {
  const marca = condicion ? "OK  " : "FALLO";
  if (!condicion) fallos.push(`${que} ${detalle}`);
  console.log(`${marca} ${que}${detalle ? ` — ${detalle}` : ""}`);
}

// --- conexión ---
const ws = new WebSocket(`ws://127.0.0.1:${puerto}/session`);
await new Promise((listo, fallo) => {
  ws.addEventListener("open", listo, { once: true });
  ws.addEventListener("error", () => fallo(new Error("no se pudo abrir la sesión BiDi")), { once: true });
});

let siguiente = 1;
const pendientes = new Map();
ws.addEventListener("message", (evento) => {
  const mensaje = JSON.parse(evento.data);
  const resolver = pendientes.get(mensaje.id);
  if (resolver) {
    pendientes.delete(mensaje.id);
    resolver(mensaje);
  }
});

function enviar(method, params = {}) {
  const id = siguiente++;
  ws.send(JSON.stringify({ id, method, params }));
  return new Promise((listo) => pendientes.set(id, listo));
}

// Un comando que falla devuelve `error`; se propaga para que el script no siga
// comprobando pantallas que nunca se cargaron.
async function exigir(method, params) {
  const respuesta = await enviar(method, params);
  if (respuesta.error) throw new Error(`${method}: ${mensajeDe(respuesta.error)}`);
  return respuesta.result;
}

// El error puede venir como texto o como objeto, según el comando.
const mensajeDe = (error) => (typeof error === "string" ? error : error?.message ?? JSON.stringify(error));

// Un navegador ya arrancado puede tener una sesión abierta de una pasada anterior y
// rechaza crear otra: los comandos funcionan igual sobre la que hay, así que ese error
// concreto no es un fallo.
const nueva = await enviar("session.new", { capabilities: {} });
if (nueva.error && !/session not created/i.test(mensajeDe(nueva.error))) {
  throw new Error(`session.new: ${mensajeDe(nueva.error)}`);
}
const { contexts } = await exigir("browsingContext.getTree", {});
const contexto = contexts[0].context;

const ir = async (ruta) => {
  await exigir("browsingContext.navigate", { context: contexto, url: base + ruta, wait: "complete" });
};

const evaluar = async (expresion) => {
  const respuesta = await exigir("script.evaluate", {
    expression: expresion,
    target: { context: contexto },
    awaitPromise: true,
    resultOwnership: "none",
  });
  // BiDi puede devolver la excepción en la raíz o dentro de `result`.
  if (respuesta.type === "exception") throw new Error(`la página lanzó: ${respuesta.exceptionDetails?.text}`);
  if (!respuesta.result) throw new Error(`respuesta inesperada de la página: ${JSON.stringify(respuesta).slice(0, 300)}`);

  const { result } = respuesta;
  if (result.type === "exception") throw new Error(`la página lanzó: ${result.exceptionDetails?.text}`);
  return result.value;
};

// BiDi devuelve los objetos por referencia (una lista de pares tipo/valor), así que la
// página serializa a texto y aquí se parsea: la expresión debe resolverse en un string.
const evaluarJSON = async (expresion) => JSON.parse(await evaluar(expresion));


const texto = () => evaluar("document.body.innerText");

// --- 1. el editor sin sesión cae en el login ---
await ir("/");
await dormir(2500); // margen para que el 401 de /api/auth/me llegue y el router decida
comprobar("la raíz acaba en /login", (await evaluar("location.pathname")) === "/login", await evaluar("location.pathname"));
const login = await texto();
const hayCampo = await evaluar(`!!document.querySelector('input[type="password"]')`);
comprobar("se ve el formulario de entrada", login.includes("Entrar") && hayCampo === true, JSON.stringify(login));

// --- 2. el runtime de la tablet ---
await ir("/p");
await dormir(800);
const runtime = await texto();
comprobar("el runtime pide emparejarse", runtime.includes("Conectar esta tablet"), JSON.stringify(runtime));

// --- 3. login de verdad, con la cookie same-origin ---
const entrar = await evaluarJSON(`
  fetch("/api/auth/login", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ password: ${JSON.stringify(PASSWORD)} }),
  }).then(async (r) => JSON.stringify({ status: r.status, cuerpo: await r.json() }))
`);
comprobar("el login responde 200", entrar.status === 200, JSON.stringify(entrar));

await ir("/editor/ajustes/servidores");
await dormir(1500);
const servidores = await texto();
comprobar("la sesión abre el editor", servidores.includes("Servidores jaso-rc"), JSON.stringify(servidores));
comprobar("el editor lista el menú", servidores.includes("Mandos") && servidores.includes("Tablets"));

// --- 4. un servidor creado desde la propia página aparece en la lista ---
const nombre = `sala-${Date.now()}`;
const creado = await evaluarJSON(`
  fetch("/api/servers", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ name: ${JSON.stringify(nombre)}, baseUrl: "http://127.0.0.1:9/", token: "token-de-prueba" }),
  }).then(async (r) => JSON.stringify({ status: r.status, cuerpo: await r.json() }))
`);
comprobar("crear servidor responde 201", creado.status === 201, JSON.stringify(creado));

await ir("/editor/ajustes/servidores");
await dormir(1500);
const conServidor = await texto();
comprobar("la interfaz pinta el servidor nuevo", conServidor.includes(nombre), JSON.stringify(conServidor));

// --- 5. el editor de layouts carga el documento ---
//
// El registro lleva el documento en el campo `layout`; si el servidor lo llamara de otra
// forma, el editor se quedaría en blanco. Es justo lo que encontró el banco de paridad.
const nombreLayout = `aula-${Date.now()}`;
const documento = {
  schemaVersion: 2,
  name: nombreLayout,
  pages: [{ id: "p1", title: "Principal", columns: 6, widgets: [
    { id: "encender", kind: "button", x: 0, y: 0, w: 1, h: 1, label: "Encender",
      ref: { serverId: creado.cuerpo.id, deviceId: "proyector" }, command: "power_on" },
  ] }],
};
const layoutCreado = await evaluarJSON(`
  fetch("/api/layouts", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(${JSON.stringify(documento)}),
  }).then(async (r) => JSON.stringify({ status: r.status, cuerpo: await r.json() }))
`);
comprobar("crear layout responde 201", layoutCreado.status === 201, JSON.stringify(layoutCreado).slice(0, 200));
comprobar("el registro trae el documento en `layout`", !!layoutCreado.cuerpo.layout, Object.keys(layoutCreado.cuerpo).join(","));

await ir(`/editor/mandos/${layoutCreado.cuerpo.id}`);
await dormir(1800);
const editor = await texto();
// El nombre del layout vive en un <input> (su valor no está en innerText), así que se
// mira el valor; y si un servidor no contesta se avisa, sin dar por roto lo suyo.
const nombreEnElFormulario = await evaluar(
  `[...document.querySelectorAll("input")].some((i) => i.value === ${JSON.stringify(nombreLayout)})`,
);
comprobar("el editor pinta el documento guardado", editor.includes("Guardar") && editor.includes("Adornos") && nombreEnElFormulario === true,
  JSON.stringify(editor).slice(0, 300));
comprobar("el editor avisa del servidor que no contesta", editor.includes("no responde: pueden faltar algunos"), JSON.stringify(editor).slice(0, 600));
comprobar("y no da por roto lo que no ha podido comprobar", !editor.includes("ya no existe"));

// --- 6. el runtime también sigue en pie tras todo esto ---
await ir("/p");
await dormir(800);
comprobar("el runtime sigue pidiendo emparejarse", (await texto()).includes("Conectar esta tablet"));

console.log(fallos.length === 0 ? "\nTODO OK" : `\n${fallos.length} FALLOS`);
ws.close();
process.exit(fallos.length === 0 ? 0 : 1);
