# Política de seguridad

[English](SECURITY.md)

## Versiones con soporte

| Versión | Soporte |
|---|:-:|
| 0.4.x | ✅ |
| < 0.4 | ❌ |

Los arreglos salen en la última versión 0.4.x; la 0.3.x ya no recibe arreglos. Para actualizar: `sudo tonatiuh update <paquete>`, o graba la imagen de SD nueva; desde la 0.3, mira [Actualizar desde la 0.3](docs/es/instalacion.md#actualizar-desde-la-03).

## Cómo reportar una vulnerabilidad

**No abras un issue, una discusión ni un pull request público para una vulnerabilidad.**

Repórtala en privado desde la pestaña **Security** de este repositorio, con **Report a vulnerability** (el reporte privado de vulnerabilidades de GitHub). Solo los mantenedores ven el reporte, y ahí mismo se trabaja contigo el arreglo y el aviso.

Incluye, por favor:

- la versión de Tonatiuh (la muestra `sudo tonatiuh status`) y cómo se instaló (paquete o imagen de SD);
- el sistema: distribución de Linux y arquitectura, o el modelo de Raspberry Pi;
- qué necesita quien ataca (estar en tu red de casa, en internet, con sesión, con el PIN…) y qué puede hacer;
- los pasos para reproducirla y, si la tienes, una prueba de concepto;
- si piensas publicarla, y cuándo.

No pongas datos de tu propia red: en los ejemplos usa las direcciones de documentación (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) y las MACs `00:00:5E:00:53:xx`.

## Qué esperar

- Acuse de recibo en **7 días** como máximo.
- Una primera evaluación (si la reproducimos y qué tan grave es) en **14 días**.
- El arreglo en una versión 0.4.x en cuanto esté listo, y un GitHub Security Advisory al publicarlo, con tu crédito si lo quieres.

A Tonatiuh lo mantienen voluntarios: danos hasta **90 días** antes de publicarla; acordamos la fecha contigo.

## Alcance

Dentro: el código de este repositorio, el paquete de cada versión, la imagen de SD y la configuración que instalan por defecto (la puerta web, la API, los contenedores, el instalador y el comando `tonatiuh`).

Fuera: vulnerabilidades de software de terceros que no se deban a cómo lo usa Tonatiuh (repórtalas a su proyecto) y ataques que necesitan ser root en el equipo donde corre Tonatiuh.

## Verificar una versión

Cada versión va firmada. El manual explica cómo comprobar la firma: [docs/es/instalacion.md](docs/es/instalacion.md).
