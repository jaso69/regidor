# Regidor

Control de sala desde una tablet: proyectores, pantallas, sonido y luces en un solo mando, que se dibuja a medida y se
abre en el navegador. Forma parte de [StudioAV-OS](https://studioav-os.com).

![Mando de una sala de reuniones en una tablet](docs/regidor.webp)

**En desarrollo.** Todavía no se ha probado con una tablet ni con los equipos de una sala real.

## Cómo se usa

Abre **Regidor**. La primera vez se pone en marcha, y desde entonces arranca con el equipo. No pide contraseña a quien está
delante. Tiene tres pestañas:

1. **Equipos:** da de alta los de la sala, por catálogo o con sus comandos.
2. **Mandos:** dibuja lo que se verá en las tablets.
3. **Tablets:** añade cada una y apunta con su cámara al código QR que sale. Se conecta una sola vez, y después entra sola.

Para configurarlo desde otro ordenador hace falta una contraseña, que se pone en **Ajustes**. Para apagarlo, botón derecho
en su icono, «Apagar Regidor».

## Límites

- Va por HTTP, sin cifrar, también la contraseña si se configura desde otro ordenador: es para la red de la sala, no para
  internet.
- Las tablets guardan la dirección del equipo de la sala: conviene que sea fija (se reserva en el router). Si cambia, hay
  que volver a conectarlas.
- Cualquiera con una sesión abierta en el equipo de la sala puede configurarlo.

## Piezas

| Pieza | Qué hace |
|---|---|
| `regidor-control` ([jaso-rc](jaso-rc)) | Habla con los equipos. Solo escucha dentro del equipo (puerto 8480) |
| `regidor-panel` ([jaso-panel-go](jaso-panel-go), con la interfaz de [frontend-rc](frontend-rc)) | Lo que se ve, en el equipo y en las tablets. Puerto 80 |
| `regidor-preparar` | La configuración propia de cada equipo |

La configuración está en `/etc/regidor`; los equipos y los paneles, en `/var/lib/regidor*`. El paquete se construye con
`scripts/deb.sh`, que necesita Go, npm y dpkg-deb.

## Licencia

GPL-3.0 o posterior ([LICENSE](LICENSE)). Las bibliotecas que lleva dentro tienen las suyas:
`/usr/share/doc/regidor/licencias-de-terceros.txt`.
