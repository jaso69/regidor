# jaso-panel

Diseñador y runtime de paneles de control AV sobre [`jaso-rc`](../jaso-rc).

Alguien compone su panel en el **editor** (botones, sliders, salas, nombres legibles) y el
sistema lo materializa en las tablets de pared, que ejecutan el **runtime**. Es la UI de
control/operación que el plan de jaso-rc siempre contempló y nunca llegó a escribir.

**No toca jaso-rc.** De él solo consume los siete endpoints que ya publica y un token.

## Arquitectura

```
Navegador (editor · runtime)  ──same-origin──▶  jaso-panel  ──HTTPS + Bearer──▶  jaso-rc
```

El navegador **nunca** habla con jaso-rc. Ese detalle no es casual: es lo que hace que no
haga falta CORS, que el certificado autofirmado de jaso-rc no moleste a ninguna tablet, que
el token no viaje jamás a un navegador, y que `allow_cidrs` solo tenga que autorizar una IP.

Además, veinte tablets mirando la misma sala generan **un** ciclo de sondeo contra jaso-rc,
no veinte. El servidor intermedio no es un peaje: es donde se resuelve el problema.

## Puesta en marcha

```sh
npm install
npm run build -w @jaso-panel/shared

cp .env.example .env
npm run admin:secret -w @jaso-panel/server     # pega el valor en JASO_PANEL_SECRET
npm run admin:password -w @jaso-panel/server   # contraseña del editor, leída sin eco

npm run dev:server
npm run dev:web       # http://localhost:5173 — proxea /api al servidor, un solo origen
```

El dev-server escucha solo en `localhost`. Para emparejar una tablet real de la LAN:
`npm run dev:web -- --host`.

Para desarrollar sin un jaso-rc delante, hay un **jaso-rc falso** que reproduce sus siete
endpoints y, sobre todo, todos sus caminos de error:

```sh
npm run dev:mock     # http://127.0.0.1:9080
```

Se le puede pedir que simule una IP fuera de `allow_cidrs`, un equipo caído o un cambio del
registro en caliente:

```sh
curl -X POST localhost:9080/__mock/forbid-network -d '{"on":true}'
curl localhost:9080/__mock/stats
```

## Estructura

| Ruta | Qué es |
|---|---|
| `packages/shared` | Tipos y esquemas Zod del layout. Única fuente de verdad, la comparten cliente y servidor |
| `apps/server` | Fastify + SQLite. **El único que conoce el token de jaso-rc** |
| `apps/web` | React. Dos modos sobre la misma base: `/editor` y `/p` (la tablet se identifica por su credencial, no por la URL) |
| `tools/mock-jaso-rc` | jaso-rc falso, para tests y desarrollo |

## Tests

```sh
npm test
```

## Estado en vivo

`GET /api/panel/stream` es un flujo SSE con el estado de los equipos del panel. No lleva id:
la tablet se identifica por su credencial, como en todo el runtime.

El sondeo lo comparte el servidor. Cuenta suscriptores por equipo: el primero enciende el
ciclo, el último lo apaga, y quien llega en medio se engancha a la última lectura cacheada.
Veinte tablets mirando la misma sala son **un** `GET /status` por equipo y ciclo; un equipo
que nadie mira no se sondea. El suelo del ciclo son 5 s, que es el timeout del propio
`status` de jaso-rc: pedirlo más rápido no da un dato más fresco, encola peticiones sobre un
equipo que aún contesta a la anterior.

Dos cosas se dicen distinto porque son distintas: `reachable: false` es una **respuesta**
(preguntamos, el equipo está caído) y viaja como estado; un fallo de red o un 502 viaja como
`error` y con `status: null`. Un estado rancio junto a un aviso de fallo llevaría a alguien a
pulsar «apagar» sobre un proyector que ya está apagado.
