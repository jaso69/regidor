# Regidor

Control de sala desde una tablet: proyectores, pantallas, sonido y luces en un solo mando, que se dibuja a medida y se
abre en el navegador. Forma parte de [StudioAV-OS](https://studioav-os.com).

![Mando de una sala de reuniones en una tablet](docs/regidor.webp)

**En desarrollo.** Todavía no se ha probado con una tablet ni con los equipos de una sala real.

## Cómo se usa

1. Abre **Regidor** y pulsa «Encender Regidor». Desde entonces arranca con el equipo.
2. **Equipos:** da de alta los de la sala, por catálogo o con sus comandos.
3. **Paneles:** dibuja el mando y publícalo.
4. En la tablet, abre la dirección que enseña la ventana y escribe el código del panel.

La contraseña de «Equipos» y «Paneles» es distinta en cada equipo y se ve en la ventana.

## Límites

- La tablet y los paneles van por HTTP, sin cifrar: es para la red de la sala, no para internet.
- Desde otro ordenador, «Equipos» se abre con `https://` y la dirección de este equipo. El navegador avisa la primera vez,
  porque el certificado lo hace el propio equipo.

## Piezas

| Pieza | Qué hace |
|---|---|
| `regidor-control` ([jaso-rc](jaso-rc)) | Habla con los equipos. Puerto 443 |
| `regidor-panel` ([jaso-panel-go](jaso-panel-go), con la interfaz de [frontend-rc](frontend-rc)) | El editor y los paneles. Puerto 80 |
| `regidor-preparar`, `regidor-enlazar` | La configuración propia de cada equipo, su certificado y la unión entre los dos |

La configuración está en `/etc/regidor`; los equipos y los paneles, en `/var/lib/regidor*`. El paquete se construye con
`scripts/deb.sh`, que necesita Go, npm y dpkg-deb.

## Licencia

GPL-3.0 o posterior ([LICENSE](LICENSE)). Las bibliotecas que lleva dentro tienen las suyas:
`/usr/share/doc/regidor/licencias-de-terceros.txt`.
