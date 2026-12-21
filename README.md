# devutils

devutils es una colección de utilidades de desarrollo para la terminal. La primera es un ayudante de Docker: comandos para el día a día (`ps`, `logs`, `shell`, `clean`, Compose…) y un panel interactivo con CPU y memoria en vivo, logs, inspección y acciones sobre contenedores, imágenes y proyectos de Compose. Funciona en Linux y en Windows (con Docker Desktop) y, si Docker Desktop está apagado, puede arrancarlo por ti.

Al ejecutar `devutils` sin argumentos en una terminal se abre un menú con las utilidades. Hoy solo Docker está disponible; Markdown → HTML, Generador de tests, Monitor de rendimiento y Analizador de logs aparecen como «próximamente».

## Instalación

Requiere Go 1.27 o superior. Con `GOTOOLCHAIN=auto` (el valor por defecto de Go) basta con tener Go 1.21 o más nuevo: la herramienta `go` descarga sola la versión que pide el módulo.

Desde un clon del repositorio:

```sh
make build        # deja el binario ./devutils
```

Cuando el módulo esté publicado en GitHub también se podrá instalar con `go install`; mientras tanto, usa `make build`:

```sh
go install github.com/bmunoz-dev/devutils/cmd/devutils@latest
```

## Compilar para Windows

Desde Linux (o desde cualquier sistema) no hace falta nada más que Go:

```sh
make build-windows   # genera dist/devutils.exe
```

El binario no usa cgo, así que es un único `.exe` que se copia donde se quiera.

## Primer uso

```sh
devutils                  # menú de utilidades (con terminal)
devutils docker           # panel interactivo de Docker
devutils docker ps        # lista los contenedores en ejecución
devutils docker ps --json | jq length
devutils docker clean --dry-run
```

Si Docker Desktop está apagado, devutils lo arranca, muestra el progreso por stderr y espera hasta 90 segundos a que responda. Con `--no-start` (o `engine.autostart = false` en la configuración) falla con un mensaje que explica cómo iniciarlo. Con un motor de Docker nativo en Linux (sin Docker Desktop) no se puede arrancar sin permisos de administrador: devutils indica el comando `sudo systemctl start docker` y sale con código 1.

### Nota sobre Docker Desktop

Docker Desktop abre su ventana cada vez que arranca, lo arranque quien lo arranque, salvo que desactives *Open Docker Dashboard when Docker Desktop starts* en Settings → General. Antes de arrancarlo, devutils lee esa opción (no la cambia) y, si sigue activada, avisa por stderr, o bajo el indicador de espera en el panel. Aun con la opción desactivada, Docker Desktop sigue mostrando su icono en la barra del sistema mientras corre, porque el motor vive dentro de su máquina virtual. Para no depender de Docker Desktop, usa el motor nativo (ver abajo).

### Motor de Docker nativo (sin Docker Desktop)

devutils funciona igual con Docker Engine instalado directamente en Linux (el paquete `docker-ce`, sin máquina virtual): usa el socket `/var/run/docker.sock` cuando el contexto activo es `default` (o el que indique `DOCKER_HOST`). Lo único que cambia es que devutils no arranca ni detiene ese motor, porque haría falta `sudo`; en su lugar muestra el comando que hay que ejecutar.

Para tenerlo, instala Docker Engine siguiendo la guía oficial de Docker para Ubuntu, añade tu usuario al grupo `docker` (`sudo usermod -aG docker $USER`) y vuelve a iniciar sesión. Si no quieres que el motor esté corriendo desde el arranque del equipo, deja que systemd lo inicie la primera vez que algo lo use: `sudo systemctl disable docker.service` y `sudo systemctl enable --now docker.socket`. Así el primer comando de devutils (o de `docker`) lo despierta sin `sudo`; ese primero tarda un par de segundos más. Si el motor tarda más de 3 segundos en responder, ese primer comando falla y basta con repetirlo. Por último, `docker context use default` hace que devutils y el CLI de Docker usen el motor nativo en lugar de Docker Desktop.

Ten en cuenta que los contenedores, imágenes y volúmenes de Docker Desktop viven en su máquina virtual y el motor nativo no los ve. Los volúmenes con datos (por ejemplo, bases de datos) hay que copiarlos antes de dejar de usar Docker Desktop; las imágenes se vuelven a descargar o construir. Mientras tanto, los dos motores pueden convivir y `docker context use desktop-linux` o `docker context use default` elige cuál usar.

Si el socket existe pero tu usuario no tiene permiso para abrirlo (por ejemplo, justo después de añadirte al grupo `docker` sin volver a iniciar sesión), devutils lo dice así en vez de tratar el motor como apagado, y no intenta arrancar nada.

## Referencia de comandos

Todos los comandos de Docker cuelgan de `devutils docker`. Un contenedor se puede indicar por su nombre exacto, por su ID o el comienzo del ID (3 caracteres o más), por el nombre de su servicio de Compose o por una parte de su nombre (sin distinguir mayúsculas), y en ese orden: gana el primer criterio que encuentra algo. Si un criterio encuentra varios contenedores, el comando falla con código 2 y lista los candidatos en vez de actuar sobre el primero (con terminal, pregunta cuál). Los proyectos de Compose se indican por su nombre exacto o por el comienzo de su nombre.

| Comando | Qué hace |
| --- | --- |
| `devutils` | Menú de utilidades (con terminal); sin terminal imprime la ayuda |
| `devutils version` | Muestra la versión |
| `devutils completion bash\|zsh\|fish\|powershell` | Genera el script de autocompletado |
| `devutils docker` | Panel interactivo; sin terminal (o con `--json`) equivale a `ps` |
| `devutils docker ps [-a]` | Lista los contenedores (`-a` incluye los detenidos) |
| `devutils docker logs <contenedor> [-f] [--tail N] [--since 10m] [--grep texto]` | Logs de un contenedor |
| `devutils docker start\|stop\|restart <contenedor>...` | Ciclo de vida de contenedores |
| `devutils docker rm <contenedor>... [-f]` | Elimina contenedores (`-f` también los que están en ejecución) |
| `devutils docker stats [contenedor]...` | Uso de CPU y memoria de los contenedores en ejecución (los demás se omiten; si una lectura falla, muestra el resto y sale con código 1) |
| `devutils docker shell <contenedor> [--cmd sh]` | Shell interactiva dentro de un contenedor (bash si existe, si no sh) |
| `devutils docker images` | Lista las imágenes |
| `devutils docker images pull <imagen>` | Descarga una imagen |
| `devutils docker images rm <imagen>... [-f]` | Elimina imágenes; antes de confirmar muestra cuánto libera cada una |
| `devutils docker compose ls` | Proyectos de Compose conocidos |
| `devutils docker compose add <carpeta>` | Registra la carpeta de un proyecto, con el nombre que le daría Compose (ver «Configuración») |
| `devutils docker compose up <proyecto> [--build]` | Levanta un proyecto (`up -d`) |
| `devutils docker compose down <proyecto>` | Detiene y elimina un proyecto |
| `devutils docker compose restart\|build\|logs <proyecto>` | Reinicia, construye o muestra los logs (`logs -f` los sigue) |
| `devutils docker clean [opciones]` | Libera espacio (ver abajo) |
| `devutils docker engine status\|start\|stop` | Estado (en ejecución, detenido o sin permiso; en `--json`: `running`, `stopped` o `no_access`), arranque y parada del motor (`stop` detiene Docker Desktop) |

Opciones globales, válidas en todos los comandos:

| Opción | Efecto |
| --- | --- |
| `--json` | Salida en JSON (claves en `snake_case`, contrato estable) |
| `--no-color` | Desactiva los colores |
| `-q`, `--quiet` | Solo muestra errores |
| `-v`, `--verbose` | Reservada para el futuro: aún no cambia la salida |
| `-y`, `--yes` | Responde sí a las confirmaciones |
| `--no-start` | No arranca el motor si está apagado |

Los datos van a stdout y los mensajes, el progreso y los errores a stderr, de modo que `devutils docker ps --json | jq` siempre recibe JSON válido. Los colores solo se usan si stdout es una terminal y `NO_COLOR` no está definida; `FORCE_COLOR` los fuerza y `TERM=dumb` los desactiva.

### Limpieza

`devutils docker clean` es conservador: por defecto solo toca contenedores detenidos, imágenes colgantes, redes sin uso y caché de build. Todo lo demás necesita una opción explícita:

- `--dry-run`: muestra el plan sin borrar nada.
- `--images`: incluye todas las imágenes sin uso, no solo las colgantes.
- `--volumes`: incluye los volúmenes anónimos sin uso.
- `--named-volumes`: incluye los volúmenes con nombre sin uso (pueden contener bases de datos) y pide una segunda confirmación.
- `--build-cache`: incluye la caché de build. Ya forma parte de la limpieza por defecto, así que hoy no cambia nada; existe para pedirla de forma explícita.

Con `--json` y `--dry-run` imprime el plan en JSON. Con `--json` sin `--dry-run` muestra antes el plan legible por stderr y al terminar imprime en stdout `{"plan": …, "reclaimed": N}` (bytes liberados).

Las acciones destructivas (`rm`, `images rm`, `clean`, `compose down`) piden confirmación. Sin terminal y sin `--yes` fallan con código 2 indicando que añadas `--yes`.

## Configuración

El archivo es opcional. Su ubicación es `os.UserConfigDir()/devutils/config.toml`:

- Linux: `~/.config/devutils/config.toml`
- Windows: `%AppData%\devutils\config.toml`

Ejemplo con todas las claves y sus valores por defecto:

```toml
[engine]
# Arranca Docker si está apagado.
autostart = true

[ui]
# Cada cuánto se actualiza el panel.
refresh_interval = "1s"
# Por ahora solo existe "default".
theme = "default"
# Shell para "shell" y la tecla s; vacío = bash si existe, si no sh.
shell = ""

[compose.projects]
# Nombre del proyecto en Compose = carpeta, además de los registrados con
# "compose add".
nexus_soft = "/home/usuario/proyectos/nexus_soft"
```

En `[compose.projects]` la clave tiene que ser el nombre del proyecto tal como lo usa Compose, porque devutils lo pasa con `docker compose -p <nombre>`: con otro nombre, Compose crearía un proyecto paralelo con volúmenes vacíos en vez de manejar el existente. Ese nombre es, en este orden, `COMPOSE_PROJECT_NAME` del archivo `.env` de la carpeta, la clave `name:` del archivo compose o el nombre de la carpeta (en minúsculas y solo con letras, números, `-` y `_`). `compose add` lo calcula solo siguiendo esas mismas reglas; si `name:` usa variables (`${…}`), toma el nombre de la carpeta.

Las variables de entorno tienen prioridad sobre el archivo, y las opciones de la línea de comandos sobre ambos:

| Variable | Clave equivalente |
| --- | --- |
| `DEVUTILS_ENGINE_AUTOSTART` | `engine.autostart` (`true` o `false`) |
| `DEVUTILS_UI_REFRESH_INTERVAL` | `ui.refresh_interval` (por ejemplo `500ms`, `2s`) |
| `DEVUTILS_UI_THEME` | `ui.theme` |
| `DEVUTILS_UI_SHELL` | `ui.shell` |

Los proyectos añadidos con `compose add` se guardan aparte, en `os.UserCacheDir()/devutils/projects.json`.

## Atajos del panel

Se abre con `devutils docker`. Tiene tres pestañas: contenedores, imágenes y limpieza. La barra inferior muestra siempre las teclas útiles para lo seleccionado; `?` abre la ayuda completa.

| Tecla | Acción |
| --- | --- |
| `↑`/`k`, `↓`/`j` | Subir y bajar |
| `enter`, `space` | Plegar o desplegar un proyecto (en la pestaña de limpieza, abre el asistente) |
| `tab`, `shift+tab` | Pestaña siguiente o anterior |
| `1`, `2`, `3` | Ir a contenedores, imágenes o limpieza |
| `l` | Logs del contenedor |
| `i` | Inspeccionar el contenedor |
| `s` | Shell dentro del contenedor (al salir vuelve al panel) |
| `r` | Reiniciar el contenedor |
| `x` | Detener o iniciar el contenedor |
| `D` | Eliminar el contenedor o la imagen (con confirmación) |
| `u` / `d` | Levantar / bajar el proyecto de Compose seleccionado |
| `R` / `b` | Reiniciar / construir el proyecto |
| `p` | Descargar una imagen (pestaña de imágenes) |
| `/` | Paleta de acciones |
| `?` | Ayuda completa |
| `esc` | Cerrar el diálogo abierto |
| `q`, `ctrl+c` | Salir |

Dentro de la vista de logs: `↑`/`↓` y `pgup`/`pgdn` desplazan, `space` pausa y reanuda, `/` filtra, `G` va al final y `esc` o `q` vuelven. Dentro de la inspección: `↑`/`↓` eligen una variable, `v` muestra u oculta su valor y `esc` vuelve.

## Códigos de salida

| Código | Significado |
| --- | --- |
| `0` | Todo bien |
| `1` | Error general (por ejemplo, el motor no responde) |
| `2` | Error de uso: opciones inválidas, nombre ambiguo, falta `--yes` sin terminal |
| `130` | Interrumpido con Ctrl+C |

## Desarrollo

```sh
make build              # ./devutils
make build-windows      # dist/devutils.exe
make test               # pruebas unitarias (usan dobles, no necesitan Docker)
make test-integration   # pruebas contra un motor real: necesitan Docker corriendo
make lint               # go vet y staticcheck
make clean              # borra el binario y dist/
```

`make lint` ejecuta staticcheck con `go run`, así que no hay que instalarlo; la configuración está en `staticcheck.conf`. El código (nombres y comentarios) está en inglés y todo lo que ve el usuario, en español.
