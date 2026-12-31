# Regidor en Google Play

Lo que se pone en Play Console. El paquete sale de `scripts/apk.sh --tienda` (`dist/play/regidor-VERSIÓN.aab`). El icono, la
cabecera y las capturas están en `dist/play/ficha/`.

**Firma.** Al crear la aplicación, antes de subir nada, en la firma de aplicaciones de Play se elige *usar una clave
propia* y se sube la de `~/.config/regidor`, cifrada con la herramienta que da la consola. Con una clave que genere Google,
la aplicación de la tienda y la que reparte el equipo de la sala no se podrían actualizar una sobre otra.
Huella SHA-256 que tiene que salir después en la consola:

`64:F8:F6:DC:A3:50:26:61:25:E9:35:16:F4:71:28:9D:D7:C2:E0:AD:FA:41:07:AE:78:F0:13:EB:33:80:D2:D1`

El nombre del paquete, `io.github.jaso69.regidor`, no se puede cambiar después.

## Ficha

- **Nombre:** Regidor: mando de sala
- **Idioma:** español (España). **Tipo:** aplicación, gratuita. **Categoría:** Herramientas
- **Correo:** info@studioav-os.com. **Web:** https://studioav-os.com/regidor/
- **Privacidad:** https://studioav-os.com/regidor/privacidad/

**Descripción breve**

> Proyector, sonido, cámaras y luces de tu sala, desde la tablet.

**Descripción completa**

> Regidor convierte una tablet o un móvil en el mando de una sala: proyectores, pantallas, sonido, cámaras y luces, en una sola pantalla y a medida.
>
> • Enciende o apaga la sala entera con un botón.
> • Cambia la entrada del proyector o de la matriz.
> • Sube, baja y silencia los micrófonos.
> • Mueve la cámara y guarda sus posiciones.
> • Regula las luces.
> • Los botones se iluminan cuando el equipo confirma la orden, si el equipo sabe decirlo.
> • El mando se ajusta a cada pantalla, de pie o apaisada, y ocupa la pantalla completa.
> • Se conecta una vez, con un código QR, y después entra sola.
> • Sin publicidad, sin registro y sin seguimiento.
>
> NECESITA REGIDOR EN LA SALA
> Esta aplicación es el mando. Hace falta un ordenador Linux con Regidor, que es gratuito y de código abierto, en la misma red. Ahí se dan de alta los equipos y se dibuja el mando.
>
> ¿Aún no lo tienes? Toca «Probar sin equipo» para manejar una sala de demostración.
>
> Descarga e información: https://studioav-os.com/regidor/

**Novedades de la 0.14.0**

> Primera versión en Google Play. Se puede probar sin equipo.

**Gráficos:** `icono-512.png`, `cabecera-1024x500.png`, móvil `movil-*.png`, tablet de 7" `tablet7-*.png`, tablet de 10"
`tablet10-*.png`. Son de la demostración, sin su barra de arriba.

## Formularios

- **Acceso a la aplicación:** todo o parte está restringido. Instrucciones para la revisión, en inglés, sin usuario ni contraseña:

> This app is a remote control for meeting room equipment managed by our Regidor software on a local network, so it normally needs that hardware. No account is required to review it: on the first screen ("Conectar esta tablet") tap "Probar sin equipo" (Try without equipment). A demo room opens with simulated devices: tap "Encender sala" (Turn room on) and it lights up after about three seconds; the faders, camera and light controls also respond. "Salir" (Exit) at the top right returns to the first screen.

- **Anuncios:** no. **Público:** mayores de 18 (herramienta profesional). **Noticias, salud, finanzas, administración pública:** no.
- **Clasificación de contenido:** utilidad; todo «no».
- **ID de publicidad:** no se usa.
- **Seguridad de los datos:** no se recopilan ni se comparten datos. La dirección del equipo y la clave de conexión se quedan
  en la tablet, y las órdenes van solo al equipo de la sala de quien la usa: nosotros no las recibimos.
