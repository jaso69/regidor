# Regidor

Control de sala desde una tablet: proyectores, pantallas, sonido y luces en un solo mando, que se dibuja a medida y se
abre en su propia ventana. Forma parte de [StudioAV-OS](https://studioav-os.com).

![Mando de una sala de reuniones en una tablet](docs/regidor.webp)

**En desarrollo.** Todavía no se ha probado con una tablet ni con los equipos de una sala real.

## English

Regidor is AV room control from a tablet: projectors, displays, audio, cameras and lights in a single control panel, run by
a Linux PC. It builds the panel from the devices in the room, you adapt it to your needs, and it opens in an Android app or
any browser. Free and open source, GPL-3.0.

- **Download:** `.deb` for Ubuntu and `.rpm` for Fedora, in [Releases](https://github.com/jaso69/regidor/releases/latest).
- **More information and screenshots:** [studioav-os.com/en/regidor](https://studioav-os.com/en/regidor/)
- **Language:** English and Spanish. It follows the language of the computer or the tablet, and the button at the top right
  changes it. The rest of this README is in Spanish only.
- **Status:** in development. It has not yet been tested with the devices of a real room.

Part of [StudioAV-OS](https://studioav-os.com/en/), a Linux distribution for auditoriums and control rooms. Issues in English are welcome.

## Cómo se usa

Abre **Regidor**. La primera vez se pone en marcha, y desde entonces arranca con el equipo. No pide contraseña a quien está
delante. Tiene tres pestañas:

1. **Equipos:** da de alta los de la sala, por catálogo o con sus comandos. De cada uno se marca lo que se va a manejar
   —entradas, salidas, canales, grupos de luces— y se le pone nombre. «Leer del equipo» trae lo que hay y sus nombres en
   las mesas Midas M32 y Behringer X32, las matrices Extron y Kramer, los DSP Biamp Tesira y Q-SYS, la pasarela DALI de
   Lunatone, los proyectores PJLink y los presets de las cámaras Canon.
2. **Mandos:** pon un nombre y sale ya hecho, con los botones de esos equipos. Después se cambia lo que haga falta.
3. **Tablets:** añade cada una y apunta con su cámara al código QR que sale. Se conecta una sola vez, y después entra sola.
   En las que son Android se instala ahí mismo la aplicación, para ver el mando a pantalla completa; en las demás, el navegador.

Una matriz sale entera, con sus entradas y sus salidas: se toca una entrada, las salidas a las que va y **Enter**. Cada entrada
tiene su color, y cada salida lleva el de la que está puesta. En las Extron, «Tapar imagen» va al
lado, con un botón por salida: pulsado está tapada, y sin pulsar se ve.

Un preset o una escena se carga con un toque. En las cámaras, mantenerlo 2 segundos lo guarda. En las mesas Midas y Behringer,
Extron, Kramer, Tesira, Q-SYS y DALI de Lunatone también se puede, pero viene apagado: se activa en cada botón, en el diseñador
(«Mantener pulsado lo graba»), son 4 segundos y la tablet pregunta antes. Debajo de los presets pone siempre qué se puede hacer.
Un equipo dado de alta con una versión anterior a la 0.20.0 hay que abrirlo en **Equipos** y guardarlo antes de activarlo.

El mando se ajusta a cada pantalla: los botones crecen o se recolocan según los que haya y según esté la tablet de pie o
apaisada. Con una casilla del diseñador se queda tal como se dibuja.

Si el cortafuegos del equipo no deja entrar a las tablets, como en Fedora, lo dice al abrirse: «Permitir las tablets» abre el
puerto 80, con la contraseña de un administrador. Al apagar Regidor se vuelve a cerrar.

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
| [app-android](app-android) | La aplicación de las tablets: enseña el mando a pantalla completa. Android 7 o posterior |
| `regidor-preparar` | La configuración propia de cada equipo |

La configuración está en `/etc/regidor`; los equipos y los paneles, en `/var/lib/regidor*`.

## Paquetes

`scripts/paquetes.sh` construye los dos en `dist/`. Hacen falta Go, npm, dpkg-deb, rpmbuild, un JDK y el
SDK de Android, y antes, una vez, `(cd frontend-rc && npm ci)`. La aplicación de Android va dentro de los dos.

- **StudioAV-OS y Ubuntu 24.04 o posterior:** `sudo apt install ./dist/regidor_VERSIÓN_amd64.deb`
- **Fedora:** `sudo dnf install ./dist/regidor-VERSIÓN-1.x86_64.rpm`

## Licencia

GPL-3.0 o posterior ([LICENSE](LICENSE)). Las bibliotecas que lleva dentro tienen las suyas:
`/usr/share/doc/regidor/licencias-de-terceros.txt`.
