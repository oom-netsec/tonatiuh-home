# Tonatiuh: manual de uso

Tonatiuh es un panel para ver tu red de casa: qué aparatos están conectados, si hay internet y de quién fue la culpa cuando se cayó. Se abre desde el navegador de cualquier computadora, tableta o teléfono conectado a tu red.

Este manual es para usarlo. Para instalarlo, lee [el manual de instalación](instalacion.md). Para agregar tu router, tus switches, tus puntos de acceso, tus cámaras y otros aparatos con «Agregar aparato», mira [Aparatos que Tonatiuh lee](devices/README.md) (qué lee Tonatiuh de cada marca y hasta dónde se probó) y los [tutoriales](tutorials/README.md).

> *English version: [docs/user.md](../user.md).*

## 1. El primer arranque

Al terminar, el instalador imprime dos cosas: la dirección del panel (normalmente `https://tonatiuh.local`) y un **código de un uso** de 8 letras y números. Si lo perdiste, en el servidor escribe `tonatiuh status` y lo vuelve a mostrar.

1. Abre la dirección en el navegador. La primera vez el navegador avisará que la conexión «no es privada» o que el certificado «no es de confianza»: lee la sección 2 antes de seguir.
2. Escribe el código de un uso y oprime **Seguir**.

   ![Primer paso del asistente: el código de un uso](capturas/asistente-codigo.png)

3. Elige el idioma. Lo puedes cambiar después en Ajustes.
4. Crea tu cuenta de administrador: un usuario (minúsculas, números, punto o guion) y una contraseña de **al menos 12 caracteres**. Escríbela dos veces.
5. Elige un **PIN** de 6 a 8 cifras, distinto de la contraseña. Se pide cada vez que algo cambia en un aparato (sección 6).
6. Decide si Tonatiuh mide la velocidad de internet. Para medirla se conecta unas veces al día a `speed.cloudflare.com`. Es lo único que sale a internet mientras no agregues un aparato. Puedes dejarla apagada.

   ![El paso de la velocidad, con su aviso](capturas/asistente-velocidad.png)

7. Si quieres, escribe el nombre de tu proveedor de internet y de tu casa. Los dos son opcionales.
8. Oprime **Terminar**. La página muestra la **huella del certificado**: anótala o déjala abierta para la sección 2. Después oprime **Entrar** y entra con la cuenta que acabas de crear.

   ![Al terminar: la huella del certificado](capturas/asistente-huella.png)

El código sirve **una sola vez** y vence a las 24 horas. Si escribes un código equivocado cinco veces, el asistente se bloquea 15 minutos. Nadie más en tu Wi-Fi puede quedarse con el panel sin ese código.

Si el código ya venció y no alcanzaste a terminar, la cuenta se crea desde la consola del servidor, como lo explica el manual de instalación.

## 2. El aviso del navegador y la huella

Tonatiuh cifra la conexión con un certificado que genera tu propio servidor, no una empresa de internet. Por eso el navegador no lo reconoce y avisa la primera vez. Es normal.

**Para comprobar que es tu Tonatiuh** y no otro aparato haciéndose pasar por él:

1. En el aviso del navegador, abre los detalles del certificado (en Chrome y Edge: «No es seguro» → «El certificado no es válido»; en Firefox: «Avanzado» → «Ver certificado»).
2. Busca la **huella SHA-256** del certificado de la autoridad (la «CA» de Tonatiuh).
3. Compárala con la que mostró el asistente al terminar. Si son iguales, acepta y sigue. Si no, no escribas tu contraseña y revisa a qué dirección entraste.

**Instalar la CA (opcional).** Si instalas el certificado de la CA de Tonatiuh en tu computadora o teléfono, el navegador deja de avisar. No es obligatorio: sin instalarlo, Tonatiuh funciona igual. La CA se baja de la página sin cifrar del servidor (`http://`, puerto 80); el manual de instalación tiene [los pasos para cada sistema](instalacion.md#instalar-la-ca). Instálala solo en tus aparatos y solo si la huella coincide.

## 3. La portada y «En tu red»

La portada resume tu casa: cuántos aparatos están en línea, cuáles piden atención, cuánto se está bajando y subiendo ahora, y quién está en casa.

![La portada](capturas/portada.png)

Mientras tu inventario está vacío (una instalación nueva), la portada es **«En tu red»**: todo lo que Tonatiuh ha visto en tu red, con su dirección, su MAC, el fabricante, cuándo se vio por última vez y si está conectado ahora. Siempre la encuentras en **Equipos → En tu red**.

![En tu red](capturas/en-tu-red.png)

Lo nuevo entra al inventario solo cuando lo apruebas:

- **Aprobar todos** aprueba de una vez todo lo pendiente, cada uno con el nombre que Tonatiuh le sugiere. Puedes cambiar los nombres después, desde la ficha de cada aparato.
- En **Equipos → Por aprobar** apruebas uno por uno, das de alta un aparato con todos sus datos o dices que reemplaza a otro.

Un aparato aprobado deja de avisar como desconocido. Lo que no apruebas sigue apareciendo en «En tu red».

## 4. Internet y el informe del proveedor

En **Operación → Salud** ves si hay internet, la latencia, la pérdida de paquetes y la última velocidad medida.

En **Operación → Proveedor** ves cuánto tiempo no hubo internet en los últimos 30 días, por día y por mes, y **de quién fue la falla**:

- **Por el proveedor:** el módem de tu casa contestaba, pero internet no.
- **En la casa:** falló algo de tu lado (el módem, un cable, la corriente).

El título del informe es el nombre del proveedor que escribiste en el primer arranque. El botón **Imprimir** lo deja listo para papel, por si tienes que reclamar.

![El informe del proveedor](capturas/proveedor.png)

En **Operación → Salud** también está la salud del servidor donde corre Tonatiuh: temperatura, memoria, disco y carga. En una Raspberry Pi, además, avisa si le faltó corriente o si se frenó por calor.

![Salud](capturas/salud.png)

## 5. Las cámaras

En **Cámaras** ves todas tus cámaras, cada una con su lugar en la casa y si está en línea. Para cuidar la red y el servidor, el video está apagado hasta que tocas una cámara o **Encender todas**. Una cámara aparece aquí cuando la agregas como aparato (en **Equipos**) con su tipo de cámara; su contraseña se escribe una vez en su ficha y Tonatiuh no la vuelve a mostrar.

![Cámaras](capturas/camaras.png)

## 6. El PIN: lo que cambia algo

Mirar nunca pide PIN. Lo que **cambia algo** en un aparato o en Tonatiuh sí lo pide, y queda anotado en la **bitácora** (**Operación → Bitácora**): quién lo hizo, cuándo y qué pasó.

Piden PIN:

- **Bloquear o desbloquear** un aparato en el Wi-Fi. Sale de tu red hasta que lo desbloquees.
- **Cambiar un puerto del switch**: apagarlo, prenderlo, reiniciarlo, cambiar su VLAN o su energía (PoE), o aplicar un plan de puerto. Si apagas el puerto equivocado, se corta lo que esté conectado ahí: Tonatiuh avisa antes qué queda sin red.
- **Programar** una de esas acciones para más tarde, o confirmar una programada.
- **Cuentas**: crear, editar o borrar usuarios, y crear o revocar llaves de pantallas de pared.
- **Agentes de las computadoras**: darlos de alta, cambiar su contraseña o revocarlos.
- **Respaldos de configuración**: bajar el archivo completo (trae contraseñas) o borrar un respaldo.
- **Importar** un inventario completo.

Si escribes mal el PIN varias veces seguidas, se bloquea unos minutos.

## 7. Cuentas y roles

En **Ajustes → Usuarios** el administrador crea las cuentas de la familia. Hay tres roles:

| Rol | Qué puede |
|---|---|
| **Administra** (administrador) | Todo: ver, aprobar aparatos, editar el inventario y, con el PIN, las acciones de la sección 6. |
| **Lector** | Ve todo, no cambia nada. Útil para que cualquiera en casa sepa si hay internet. |
| **Pared** | Una pantalla fija (una tableta en la pared). Entra con una **llave** en lugar de usuario y contraseña, y solo muestra. |

![Usuarios](capturas/usuarios.png)

Cada persona tiene su propia cuenta y sus preferencias: idioma, tema y si quiere menos movimiento en la pantalla. El PIN es uno solo para la casa; compártelo solo con quien deba poder cambiar cosas.

## 8. Si algo no funciona

- **No abre `tonatiuh.local`:** usa la dirección IP del servidor (la imprime el instalador y la repite `tonatiuh status`).
- **Olvidé la contraseña:** otro administrador te pone una nueva en **Ajustes → Usuarios**. Si no hay otro, se hace desde la consola del servidor (manual de instalación).
- **Un aparato aparece como caído:** su ficha dice desde cuándo y qué revisar. En **Operación → Salud** están los avisos de toda la red.
