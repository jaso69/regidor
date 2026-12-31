import { randomBytes } from "node:crypto";

const secret = randomBytes(32).toString("base64");

console.log("Clave de cifrado para los tokens de jaso-rc en reposo.");
console.log("Guárdala fuera del repositorio. Si la pierdes, hay que volver a introducir los tokens.\n");
console.log(`JASO_PANEL_SECRET=${secret}`);
