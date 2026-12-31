# Samsung MDC — Multiple Display Control

> Nota del driver `samsung-mdc` de jaso-rc. Displays profesionales Samsung
> (series QM, QB, DM, UD…) por TCP **1515**.

## La trama

| 0xAA | Cmd | ID | Len | Data[0..N] | Checksum |

- **0xAA** — cabecera fija de toda trama MDC.
- **Cmd** — código de comando (`0x11` power, `0x12` volumen, `0x13` mute, `0x14` fuente).
- **ID** — Display ID, la dirección del equipo. `0xFE` = broadcast (todos).
- **Len** — número de bytes de `Data`. **`0` = consulta** (leer el valor actual).
- **Checksum** — **suma** de `Cmd+ID+Len+Data` **módulo 256**. Se descarta el acarreo.

El checksum es una **suma**, no el XOR de Philips SICP. Ejemplo con acarreo:
`11 + FE + 01 + 01 = 0x111` → el checksum es **`0x11`**.

```
Power ON  (ID 1):   AA 11 01 01 01 14
Power OFF (ID 1):   AA 11 01 01 00 13
Power ?   (ID 1):   AA 11 01 00 12          ← Len 0: consulta
Power ON  (broadcast): AA 11 FE 01 01 11
```

## La respuesta

| 0xAA | 0xFF | ID | Len | 'A' \| 'N' | Cmd | Val… | Checksum |

`0xFF` es el código de respuesta. El primer byte de los datos es **`'A'` (0x41) = ACK**
o **`'N'` (0x4E) = NAK**; le sigue el comando al que responde y el valor devuelto.
`Len` cuenta los datos (`'A'/'N'` + `Cmd` + `Val`), así que la trama mide `Len+5`.

El driver valida cabecera, longitud y checksum de la respuesta, y traduce un NAK a
un error legible.

## Cómo se configura

El valor de cada comando en el catálogo es **el código de comando y sus datos en
hex** — igual que en `philips-sicp`. El driver pone la trama, el ID y el checksum.

```yaml
commands:
  power_on:    "11 01"
  power_off:   "11 00"
  power_query: "11"        # sin datos = consulta
  mute_on:     "13 01"
  mute_off:    "13 00"
  volume_set:  "12 %v"     # 'value' DECIMAL 0–100
  input_hdmi1: "14 21"
  input_hdmi2: "14 23"
```

Se amplía añadiendo líneas, sin tocar Go: cualquier `CMD DATA…` del manual MDC vale.
Los comandos que ofrece la UI están en `Catalog()` (`internal/drivers/samsungmdc`).

### El hueco `%v`

`%v` es **un byte** que llega en el parámetro `value` de la petición, como en
`midas-x32`. Es **decimal**, no hex: `/volume_set?value=50` manda `0x32`. El volumen
se valida contra su máximo real (100 = `0x64`).

### El id de display

Sale de `network.monitor_id` (el mismo campo que usa el Monitor ID de Philips), y en
la UI es el campo **«Id de display»**. Si se deja vacío, el driver usa **`0xFE`
(broadcast)**, que funciona contra cualquier display sin saber su ID — lo normal con
un display por IP. En daisy-chain, dale a cada equipo su ID.

> Nota: por el convenio de `monitor_id` (`0` = «sin especificar»), el ID `0` no se
> puede fijar explícitamente; el broadcast lo alcanza igual.

## Estado

`Status()` manda `power_query` (`0x11` sin datos) y traduce el valor: `0x00` → off,
`0x01` → on. Un display que no responde se reporta como `reachable:false`, no como un
error del sistema.

## Límites

- **Solo red.** Por RS-232 (9600 8N1) hay un modelo en el catálogo con `generic-serial`
  y la trama cruda escrita a mano, con el ID fijado a broadcast y el checksum
  precalculado: no admite otro ID ni volumen parametrizable.
- Un display **apagado del todo** puede no responder al puerto 1515 (según modelo y la
  opción *Network Standby*).
