# devutils

devutils es una colección de utilidades de desarrollo para la terminal. Hoy tiene dos:

- **Docker**: comandos para el día a día (`ps`, `logs`, `shell`, `clean`, Compose…) y un panel interactivo con CPU y memoria en vivo, logs, inspección y acciones sobre contenedores, imágenes y proyectos de Compose. Si Docker Desktop está apagado, puede arrancarlo por ti.
- **Markdown → HTML**: muestra un documento en el navegador y lo actualiza mientras lo editas, o lo exporta como un solo archivo `.html` listo para enviar.

Funciona en Linux (con Docker Desktop o con el motor nativo) y en Windows (con Docker Desktop o con otro motor accesible, por ejemplo uno en WSL2). La utilidad de Markdown no necesita Docker.

Al ejecutar `devutils` sin argumentos en una terminal se abre un menú con las utilidades. Docker y Markdown → HTML ya están disponibles; Generador de tests, Monitor de rendimiento y Analizador de logs aparecen como «próximamente».

## Contenido

- [Instalación](#instalación)
- [Primeros pasos](#primeros-pasos)
- [Conceptos comunes](#conceptos-comunes): cómo indicar contenedores y proyectos, opciones globales, confirmaciones y salida
- [Comandos](#comandos): uso de cada comando, con ejemplos
- [Atajos: `dvu`](#atajos-dvu): la forma corta de cada comando
- [El panel interactivo](#el-panel-interactivo)
- [La pantalla de Markdown](#la-pantalla-de-markdown): sus teclas, qué se convierte y qué no
- [Docker Desktop y motor nativo](#docker-desktop-y-motor-nativo)
- [Configuración](#configuración)
- [Códigos de salida](#códigos-de-salida)
- [Desarrollo](#desarrollo)

## Instalación

Requiere Go 1.27 o superior. Con `GOTOOLCHAIN=auto` (el valor por defecto de Go) basta con tener Go 1.21 o más nuevo: la herramienta `go` descarga sola la versión que pide el módulo.

### Compilar

Desde un clon del repositorio:

```sh
make build        # deja el binario ./devutils en la carpeta del proyecto
./devutils version
```

Así compilado solo se puede ejecutar como `./devutils` desde la carpeta del proyecto. Si al escribir `devutils` la terminal responde `devutils: command not found`, es que falta instalarlo en una carpeta del `PATH`.

### Instalar para usarlo desde cualquier carpeta

```sh
make install                  # compila e instala en ~/.local/bin
make install BINDIR=~/bin     # o en otra carpeta
```

Deja disponibles dos nombres para el mismo programa: `devutils` y su forma corta `dvu` (un enlace a `devutils`; ver [Atajos](#atajos-dvu)). La carpeta tiene que estar en el `PATH`; en Ubuntu, `~/.local/bin` lo está si existe al iniciar sesión. Para comprobarlo:

```sh
devutils version
```

La copia instalada no se actualiza sola: después de cambiar el código hay que repetir `make install`. `devutils version` muestra el commit con el que se compiló.

Cuando el módulo esté publicado en GitHub también se podrá instalar sin clonar el repositorio:

```sh
go install github.com/bmunoz-dev/devutils/cmd/devutils@latest
ln -s devutils ~/go/bin/dvu     # go install no crea el nombre corto
```

### Windows

Desde Linux (o desde cualquier sistema) no hace falta nada más que Go:

```sh
make build-windows   # genera dist/devutils.exe y dist/dvu.exe
```

El binario no usa cgo, así que cada `.exe` funciona solo; `dvu.exe` es una copia de `devutils.exe` con el nombre corto. Cópialos a una carpeta incluida en el `PATH` de Windows (por ejemplo `%USERPROFILE%\bin`, añadida desde «Editar las variables de entorno») y úsalo desde PowerShell o Windows Terminal como `devutils`, o sin instalar como `.\devutils.exe`.

### Autocompletado

En bash no hay que hacer nada más: `make install` deja también los scripts de `devutils` y `dvu` en `~/.local/share/bash-completion/completions`. Basta con abrir una terminal nueva (necesita el paquete `bash-completion`, que Ubuntu trae instalado). Para otras shells, ver [`devutils completion`](#devutils-completion).

Con `<tab>` se completan los comandos, las opciones y también los nombres reales:

| Al escribir | `<tab>` sugiere |
| --- | --- |
| `dvu dlog`, `drestart`, `drm` | Todos los contenedores |
| `dvu dsh`, `dstop`, `dstat` | Los que están en ejecución |
| `dvu dstart` | Los detenidos |
| `dvu drun`, `dimg rm` | Las imágenes locales |
| `dvu dcomp up`, `down`, `logs`… | Los proyectos de Compose conocidos |
| `dvu dup` | Los proyectos conocidos y, si ninguno coincide, carpetas |
| `dvu dcomp add`, `dvu md` | Carpetas |
| `dvu mhtml`, `mview` | Carpetas y archivos `.md` o `.markdown` |

Los comandos completos (`devutils docker logs`…) completan lo mismo. Pulsar `<tab>` nunca arranca el motor: si está apagado no sugiere contenedores ni imágenes, solo los proyectos registrados.

## Primeros pasos

```sh
devutils                          # menú de utilidades
devutils docker                   # panel interactivo de Docker
devutils docker ps                # contenedores en ejecución
devutils docker logs api -f       # sigue los logs del contenedor «api»
devutils docker compose ls        # proyectos de Compose conocidos
devutils docker clean --dry-run   # qué se borraría, sin borrar nada
devutils docker engine status     # ¿está corriendo el motor?
devutils markdown                 # buscar documentos, verlos y exportarlos
devutils markdown html informe.md # crea informe.html, listo para enviar
devutils markdown view informe.md # lo muestra en el navegador mientras lo editas
```

Cualquier comando acepta `--help` (o `-h`) y muestra su uso y sus opciones: `devutils docker logs --help`.

## Conceptos comunes

### Cómo indicar un contenedor

Donde un comando pide `<contenedor>` se puede escribir cualquiera de estas cosas, que se prueban en este orden (gana el primer criterio que encuentra algo):

1. El nombre exacto: `portfolio-api-db-1`.
2. El ID completo o su comienzo, con al menos 3 caracteres: `b9b96a`.
3. El nombre del servicio de Compose: `db`.
4. Una parte del nombre, sin distinguir mayúsculas: `portfolio`.

Si un criterio encuentra varios contenedores, devutils no actúa sobre el primero: con terminal pregunta cuál, y sin terminal falla con código 2 y lista los candidatos. Si no encuentra ninguno, falla con código 2 (`ningún contenedor coincide con «…»`).

### Cómo indicar un proyecto de Compose

Donde un comando pide `<proyecto>` va el nombre exacto del proyecto o su comienzo (`portfolio` encuentra `portfolio-api`). Un nombre vacío es un error de uso. Los proyectos conocidos son los que lista [`compose ls`](#devutils-docker-compose-ls).

### Opciones globales

Valen en todos los comandos:

| Opción | Efecto |
| --- | --- |
| `--json` | Salida en JSON (claves en `snake_case`, contrato estable; las listas vacías son `[]`, nunca `null`) |
| `--no-color` | Desactiva los colores |
| `-q`, `--quiet` | Solo muestra errores |
| `--verbose` | Reservada para el futuro: aún no cambia la salida |
| `-y`, `--yes` | Responde sí a las confirmaciones |
| `--no-start` | No arranca el motor si está apagado |
| `-h`, `--help` | Muestra la ayuda del comando |

### Confirmaciones

Las acciones destructivas (`rm`, `images rm`, `clean`, `compose down`) muestran antes qué van a borrar y piden confirmación; se responde con `s`/`y` (sí) o `n` (no), o eligiendo el botón con las flechas. Sin terminal (en un script o en una tubería) y sin `--yes` fallan con código 2 indicando que añadas `--yes`. Lo mismo hace `markdown html` antes de reemplazar un archivo que no creó devutils.

### Salida, colores y motor apagado

Los datos van a stdout y los mensajes, el progreso y los errores a stderr, de modo que `devutils docker ps --json | jq` siempre recibe JSON válido. Los colores solo se usan si stdout es una terminal y `NO_COLOR` no está definida; `FORCE_COLOR` los fuerza y `TERM=dumb` los desactiva.

Si el motor de Docker no responde, los comandos que lo necesitan intentan arrancarlo (solo es posible con Docker Desktop; ver [Docker Desktop y motor nativo](#docker-desktop-y-motor-nativo)), muestran el progreso por stderr y esperan hasta 90 segundos. Con `--no-start` o `engine.autostart = false` fallan con un mensaje que explica cómo iniciarlo.

## Comandos

Los comandos de Docker cuelgan de `devutils docker` y los de Markdown, de `devutils markdown`. Todos tienen un [atajo](#atajos-dvu).

| Comando | Para qué sirve |
| --- | --- |
| [`devutils`](#devutils) | Menú de utilidades |
| [`devutils version`](#devutils-version) | Versión instalada |
| [`devutils completion`](#devutils-completion) | Script de autocompletado |
| [`devutils docker`](#devutils-docker) | Panel interactivo |
| [`devutils docker ps`](#devutils-docker-ps) | Lista contenedores |
| [`devutils docker logs`](#devutils-docker-logs) | Logs de un contenedor |
| [`devutils docker start`, `stop`, `restart`](#devutils-docker-start-stop-y-restart) | Ciclo de vida de contenedores |
| [`devutils docker rm`](#devutils-docker-rm) | Elimina contenedores |
| [`devutils docker stats`](#devutils-docker-stats) | CPU, memoria y red |
| [`devutils docker shell`](#devutils-docker-shell) | Shell dentro de un contenedor |
| [`devutils docker images`](#devutils-docker-images) | Lista imágenes |
| [`devutils docker images pull`](#devutils-docker-images-pull) | Descarga una imagen |
| [`devutils docker images rm`](#devutils-docker-images-rm) | Elimina imágenes |
| [`devutils docker up`](#devutils-docker-up) | Levanta el proyecto de la carpeta actual |
| [`devutils docker run`](#devutils-docker-run) | Crea un contenedor desde una imagen |
| [`devutils docker compose ls`](#devutils-docker-compose-ls) | Proyectos de Compose |
| [`devutils docker compose add`](#devutils-docker-compose-add) | Registra un proyecto |
| [`devutils docker compose up`](#devutils-docker-compose-up) | Levanta un proyecto |
| [`devutils docker compose down`](#devutils-docker-compose-down) | Baja un proyecto |
| [`devutils docker compose restart`, `build`](#devutils-docker-compose-restart-y-build) | Reinicia o construye un proyecto |
| [`devutils docker compose logs`](#devutils-docker-compose-logs) | Logs de un proyecto |
| [`devutils docker clean`](#devutils-docker-clean) | Libera espacio |
| [`devutils docker engine status`](#devutils-docker-engine-status) | Estado del motor |
| [`devutils docker engine start`](#devutils-docker-engine-start) | Arranca el motor |
| [`devutils docker engine stop`](#devutils-docker-engine-stop) | Detiene Docker Desktop |
| [`devutils markdown`](#devutils-markdown) | Pantalla para buscar, ver y exportar documentos |
| [`devutils markdown html`](#devutils-markdown-html) | Exporta documentos como páginas HTML |
| [`devutils markdown view`](#devutils-markdown-view) | Muestra un documento en el navegador y lo actualiza al guardar |

### `devutils`

Abre el menú de utilidades: una telaraña donde cada utilidad es un nudo y la araña camina hasta la que elijas. Se mueve con `↑`/`↓` (o `k`/`j`), los números van directo a una utilidad, `enter` la abre y `q`, `esc` o `ctrl+c` salen. Con el ratón, un clic selecciona y otro clic abre. Dentro de una utilidad, `esc` vuelve al menú y `q` sale de devutils. Las utilidades que dicen «Próximamente» se ven pero aún no se pueden abrir.

El dibujo se adapta a la terminal: la telaraña necesita 78×23, por debajo de eso el menú pasa a una lista con la araña al lado y, con menos de 58×20 o en la consola de texto de Linux (`TERM=linux`), a una lista sin dibujos.

Sin terminal (por ejemplo, en un script) imprime la ayuda en lugar del menú.

```sh
devutils
```

### `devutils version`

Muestra la versión: el commit con el que se compiló (`devutils 6de04ae`) o `dev` si se compiló sin `make`.

```sh
devutils version
```

### `devutils completion`

Genera el script de autocompletado para `bash`, `zsh`, `fish` o `powershell` y lo escribe en stdout. Cada nombre necesita el suyo: para `dvu`, genera el script con `dvu completion …` y guárdalo con ese nombre.

```sh
devutils completion bash > ~/.local/share/bash-completion/completions/devutils
devutils completion zsh > "${fpath[1]}/_devutils"
devutils completion fish > ~/.config/fish/completions/devutils.fish
devutils completion powershell | Out-String | Invoke-Expression   # en PowerShell, para la sesión actual
```

### `devutils docker`

Abre el [panel interactivo](#el-panel-interactivo). Si el motor está apagado, primero muestra una pantalla de espera mientras arranca (con `q` se abandona la espera; si se abrió desde el menú, `esc` vuelve a él). Sin terminal, o con `--json`, se comporta como `devutils docker ps`.

```sh
devutils docker
devutils docker --json      # igual que «devutils docker ps --json»
```

### `devutils docker ps`

Lista los contenedores en ejecución con su nombre, proyecto de Compose, estado, imagen y puertos (`5433→5432` significa puerto 5433 del equipo hacia el 5432 del contenedor).

| Opción | Efecto |
| --- | --- |
| `-a`, `--all` | Incluye los contenedores detenidos |

```sh
devutils docker ps
devutils docker ps -a
devutils docker ps --json | jq length               # cuántos hay en ejecución
devutils docker ps -a --json | jq -r '.[].name'     # solo los nombres
```

### `devutils docker logs`

Muestra los logs de un contenedor (por defecto, las últimas 200 líneas).

```sh
devutils docker logs <contenedor> [opciones]
```

| Opción | Efecto |
| --- | --- |
| `-f`, `--follow` | Sigue los logs en vivo hasta pulsar Ctrl+C |
| `--tail N` | Número de líneas finales; `all` para todas (por defecto `200`) |
| `--since T` | Solo desde ese momento: una duración (`10m`, `2h`) o una fecha (`2026-12-21T10:00:00`) |
| `--grep texto` | Solo las líneas que contienen ese texto, sin distinguir mayúsculas |

```sh
devutils docker logs api
devutils docker logs db -f --tail 50
devutils docker logs api --since 1h --grep error
```

### `devutils docker start`, `stop` y `restart`

Inician, detienen o reinician uno o varios contenedores; `stop` también puede detenerlos todos. Cada uno se indica como se explica en [Cómo indicar un contenedor](#cómo-indicar-un-contenedor).

```sh
devutils docker start <contenedor>...
devutils docker stop [contenedor]...
devutils docker restart <contenedor>...
```

Sin nombres, `stop` muestra los contenedores en ejecución para elegir uno, o «Todos». Sin terminal no hay lista: termina con código 2 si no se indican nombres ni `--all`.

| Opción | Efecto |
| --- | --- |
| `-a`, `--all` | Solo en `stop`: detiene todos los contenedores en ejecución, sin preguntar |

```sh
devutils docker stop                # elegir uno, o todos, de una lista
devutils docker stop --all          # detenerlos todos
devutils docker stop api db
devutils docker restart portfolio
```

### `devutils docker rm`

Elimina uno o varios contenedores. Muestra cuáles va a eliminar y pide confirmación.

| Opción | Efecto |
| --- | --- |
| `-f`, `--force` | Elimina también los que están en ejecución (sin esta opción, solo los detenidos) |

```sh
devutils docker rm old-worker
devutils docker rm api -f
devutils docker rm api db --yes     # sin preguntar (útil en scripts)
```

### `devutils docker stats`

Muestra una lectura del uso de CPU, memoria y red de los contenedores en ejecución, o solo de los indicados. Los que no están en ejecución se omiten; si una lectura falla, muestra las demás y termina con código 1. Para verlo en vivo, usa el panel.

```sh
devutils docker stats [contenedor]...
```

```sh
devutils docker stats
devutils docker stats api db
devutils docker stats --json | jq '.[] | {name, cpu_percent, mem_usage}'
```

### `devutils docker shell`

Abre una shell interactiva dentro de un contenedor en ejecución: `bash` si existe, si no `sh`. Al salir de la shell (`exit` o Ctrl+D) se vuelve a la terminal. Necesita el CLI de Docker (`docker`) en el `PATH`.

| Opción | Efecto |
| --- | --- |
| `--cmd nombre` | Usa ese ejecutable como shell (por ejemplo `zsh` o `ash`); tiene que ser un único programa, sin argumentos |

```sh
devutils docker shell api
devutils docker shell db --cmd sh
```

La shell por defecto también se puede fijar con `ui.shell` en la [configuración](#configuración).

### `devutils docker images`

Lista las imágenes: repositorio y etiqueta, ID, tamaño, fecha de creación y si algún contenedor la usa.

```sh
devutils docker images
devutils docker images --json | jq -r '.[] | select(.containers == 0) | .tags[]'   # imágenes sin uso
```

### `devutils docker images pull`

Descarga una imagen y muestra el progreso por stderr.

```sh
devutils docker images pull <imagen>
```

```sh
devutils docker images pull postgres:17
devutils docker images pull nginx            # equivale a nginx:latest
```

### `devutils docker images rm`

Elimina una o varias imágenes. Antes de confirmar muestra cada una con el espacio que libera y el total; avisa si una imagen no existe o si una etiqueta comparte imagen con otras (en ese caso borrar la etiqueta no libera espacio).

| Opción | Efecto |
| --- | --- |
| `-f`, `--force` | Elimina aunque esté en uso o tenga varias etiquetas |

```sh
devutils docker images rm redis:7.2
devutils docker images rm postgres:15-alpine postgres:17-alpine --yes
```

### `devutils docker up`

Levanta en segundo plano el proyecto de Compose de la carpeta actual, o el que se indique, y lo registra. Es la forma directa de [`compose up`](#devutils-docker-compose-up): no hace falta registrar antes la carpeta.

```sh
devutils docker up [proyecto|carpeta] [opciones]
```

| Opción | Efecto |
| --- | --- |
| `--build` | Reconstruye las imágenes antes de levantar |

```sh
cd ~/personal/portfolio-api && devutils docker up
devutils docker up portfolio-api --build     # un proyecto conocido, desde cualquier carpeta
devutils docker up ~/personal/portfolio-api  # una carpeta
```

El argumento se interpreta en este orden: nombre exacto de un proyecto conocido, carpeta y comienzo del nombre de un proyecto. Para forzar la carpeta, escribe `./nombre`. Si la carpeta ya se usa con otro nombre de proyecto, lo conserva; y si su nombre lo tienen los contenedores de otra carpeta, se detiene con código 2 para no reemplazarlos.

### `devutils docker run`

Crea un contenedor a partir de una imagen y lo arranca en segundo plano. Si la imagen no está en el equipo, la descarga. Sirve para pruebas rápidas; para algo que vayas a repetir conviene un archivo compose y [`up`](#devutils-docker-up). Necesita el CLI de Docker (`docker`) en el `PATH`.

```sh
devutils docker run <imagen> [opciones] [-- comando...]
```

| Opción | Efecto |
| --- | --- |
| `--name nombre` | Nombre del contenedor (si falta, Docker inventa uno) |
| `-p`, `--publish equipo:contenedor` | Publica un puerto; se puede repetir |
| `-e`, `--env CLAVE=valor` | Variable de entorno; se puede repetir. Solo `CLAVE` copia el valor de tu terminal |
| `-v`, `--volume origen:destino` | Monta un volumen con nombre o una carpeta (`./datos:/datos`); se puede repetir |
| `--rm` | Elimina el contenedor cuando termine |

```sh
devutils docker run postgres:17 --name db -p 5433:5432 -e POSTGRES_PASSWORD=dev -v datos:/var/lib/postgresql/data
devutils docker run alpine --rm -- sleep 60     # otro comando en lugar del de la imagen
```

Espera un segundo antes de confirmar: si el contenedor se detiene enseguida, lo dice y muestra cómo ver sus logs. Si no puede arrancar (por ejemplo, porque el puerto está ocupado), Docker lo deja creado con su nombre; devutils muestra cómo eliminarlo. Con `--json` imprime el contenedor con las mismas claves que [`ps`](#devutils-docker-ps). Para las demás opciones de Docker, usa `docker run`.

### `devutils docker compose ls`

Lista los proyectos de Compose conocidos con su estado (`en ejecución`, `en ejecución parcial`, `detenido` o `bajado`), cuántos contenedores tienen y su carpeta. Un proyecto es conocido si:

- tiene contenedores creados por Compose (aunque estén detenidos);
- se levantó con [`up`](#devutils-docker-up) o se registró con [`compose add`](#devutils-docker-compose-add);
- está en `[compose.projects]` de la [configuración](#configuración).

```sh
devutils docker compose ls
devutils docker compose ls --json | jq -r '.[] | "\(.name) \(.state)"'
```

### `devutils docker compose add`

Registra la carpeta de un proyecto de Compose para poder levantarlo aunque todavía no tenga contenedores. La carpeta tiene que contener un archivo compose (`compose.yaml`, `docker-compose.yml`…). El nombre del proyecto se calcula igual que lo hace Compose (ver [Configuración](#configuración)), para que devutils maneje el mismo proyecto que `docker compose` y no uno paralelo con volúmenes vacíos.

```sh
devutils docker compose add <carpeta>
```

```sh
devutils docker compose add ~/personal/portfolio-api
devutils docker compose add .
```

### `devutils docker compose up`

Levanta un proyecto en segundo plano (`docker compose up -d`). La salida de Compose se ve en la terminal.

| Opción | Efecto |
| --- | --- |
| `--build` | Reconstruye las imágenes antes de levantar |

```sh
devutils docker compose up portfolio-api
devutils docker compose up portfolio --build
```

### `devutils docker compose down`

Detiene y elimina los contenedores y redes de un proyecto (`docker compose down`). Pide confirmación. Los volúmenes con nombre (los datos) no se borran.

```sh
devutils docker compose down portfolio-api
devutils docker compose down portfolio-api --yes
```

### `devutils docker compose restart` y `build`

`restart` reinicia los contenedores del proyecto; `build` construye sus imágenes sin levantarlo.

```sh
devutils docker compose restart portfolio-api
devutils docker compose build portfolio-api
```

### `devutils docker compose logs`

Muestra los logs de todos los servicios del proyecto.

| Opción | Efecto |
| --- | --- |
| `-f`, `--follow` | Sigue los logs en vivo hasta pulsar Ctrl+C |

```sh
devutils docker compose logs portfolio-api
devutils docker compose logs portfolio-api -f
```

### `devutils docker clean`

Libera espacio de forma conservadora. Primero muestra el plan (qué se borrará, agrupado por tipo, y cuánto se liberará) y pide confirmación. Por defecto solo toca contenedores detenidos, imágenes colgantes (sin etiqueta), redes sin uso y caché de build; todo lo demás necesita una opción explícita. Nunca borra volúmenes en uso.

| Opción | Efecto |
| --- | --- |
| `--dry-run` | Solo muestra el plan, sin borrar nada |
| `--images` | Incluye todas las imágenes sin uso, no solo las colgantes |
| `--volumes` | Incluye los volúmenes anónimos sin uso |
| `--named-volumes` | Incluye los volúmenes con nombre sin uso, donde suelen vivir las bases de datos; los lista uno a uno y pide una segunda confirmación (con `--yes` no la pide, pero los lista igual) |
| `--build-cache` | Incluye la caché de build; ya forma parte de la limpieza por defecto, existe para pedirla de forma explícita |

```sh
devutils docker clean --dry-run              # mira antes de borrar
devutils docker clean                        # limpieza por defecto, con confirmación
devutils docker clean --images --volumes     # además imágenes sin uso y volúmenes anónimos
devutils docker clean --dry-run --json | jq .total_size
```

Las redes sin uso las borra el propio motor y no se pueden listar ni medir de antemano; por eso el plan las muestra como «Redes sin uso (sin tamaño)» aunque no haya ninguna. Con `--json` y `--dry-run` imprime el plan en JSON. Con `--json` sin `--dry-run` muestra antes el plan legible por stderr y al terminar imprime en stdout `{"plan": …, "reclaimed": N}` (bytes liberados).

### `devutils docker engine status`

Dice si el motor está corriendo y a qué socket y contexto se conecta. No arranca nada.

| Estado | En `--json` | Significado |
| --- | --- | --- |
| `en ejecución` | `running` | El motor responde |
| `detenido` | `stopped` | El motor no responde |
| `sin permiso` | `no_access` | El socket existe pero tu usuario no puede abrirlo; el mensaje explica cómo arreglarlo |

```sh
devutils docker engine status
devutils docker engine status --json
```

### `devutils docker engine start`

Arranca el motor y espera a que responda, aunque `engine.autostart` sea `false`. Solo puede hacerlo con Docker Desktop (`docker desktop start`); con el motor nativo de Linux indica el comando a ejecutar (`sudo systemctl start docker`) y, en Windows con [otro motor](#en-windows-sin-docker-desktop), pide que lo inicies por tu cuenta. Si el motor ya está corriendo, lo dice y no hace nada.

```sh
devutils docker engine start
```

### `devutils docker engine stop`

Detiene Docker Desktop (`docker desktop stop`). Con el motor nativo de Linux indica el comando a ejecutar (`sudo systemctl stop docker`) y, en Windows con [otro motor](#en-windows-sin-docker-desktop), pide que lo detengas por tu cuenta; nunca apaga Docker Desktop en su lugar.

```sh
devutils docker engine stop
```

### `devutils markdown`

Abre [la pantalla de Markdown](#la-pantalla-de-markdown), para buscar un documento en una carpeta, verlo y exportarlo. `md` es otro nombre de `markdown`. Sin carpeta busca en la actual; si es tu carpeta personal, en la última que usaste. Sin terminal muestra la ayuda.

```sh
devutils markdown
devutils markdown ~/personal/andERP
```

### `devutils markdown html`

Exporta cada documento como una sola página HTML, con las imágenes, los estilos y los diagramas dentro: se abre con doble clic y sin internet. Queda junto al documento, con el mismo nombre. Si allí hay una página creada antes por devutils, la reemplaza; si es otro archivo, pregunta. Sin archivo, en una terminal, abre un buscador para elegirlo.

| Opción | Efecto |
| --- | --- |
| `-o`, `--output <ruta>` | Otro archivo o carpeta de destino, con un solo documento; `-` escribe la página en stdout |
| `--open` | Abre la página en el navegador |
| `--entrega` | Añade un encabezado con título, autor y fecha |
| `--author`, `--date` | Cambian el autor y la fecha del encabezado; ya implican `--entrega` |
| `--title` | Cambia el título |
| `--root <carpeta>` | Carpeta de la que no salen las imágenes; ver más abajo |

```sh
devutils markdown html informe.md
devutils markdown html docs/*.md --json
devutils markdown html taller.md --entrega --author "Ana Ruiz" --open
```

- **Título**: el de `--title`, el de `title` (o `titulo`) al comienzo del documento, su primer `#` o el nombre del archivo, en ese orden.
- **Autor**: el de `--author`, el de `author` (o `autor`) al comienzo del documento (un nombre, una lista o `{name: Ana}`) o [`markdown.author`](#configuración) de la configuración. Si no hay ninguno, se exporta igual y avisa.
- **Fecha**: la de `--date`, la de `date` (o `fecha`) o la de hoy.

Lo que no se puede convertir (una imagen que falta, un enlace a un archivo que solo está en tu equipo…) se avisa por stderr, con su línea. Con varios documentos, primero pregunta todo lo que tenga que preguntar y después exporta; si uno falla, sigue con los demás y termina con código 1. `ctrl+c` deja las páginas ya escritas y termina con código 130.

Con `--json` devuelve una lista con un elemento por documento: `input`, `output`, `bytes`, `warnings` (lista de `type`, `message` y `line`, que es `0` si no se conoce) y `error` (vacío si salió bien).

Por seguridad, solo se incluyen imágenes que estén dentro de la carpeta raíz del documento, para que un `.md` ajeno no pueda llevarse otros archivos. La raíz es la carpeta superior más cercana que tenga `.git` u `.obsidian` o, si no hay, la del documento; `--root` la cambia.

### `devutils markdown view`

Muestra el documento en el navegador, igual que quedaría exportado, y lo actualiza cada vez que lo guardas, sin perder el punto de lectura. Los enlaces a otros `.md` de la misma raíz también se abren. Los avisos aparecen en una esquina de la página. Ocupa la terminal hasta que pulses `ctrl+c`. Sin archivo, en una terminal, abre un buscador para elegirlo.

Admite `--entrega`, `--author`, `--date`, `--title` y `--root`, como `html`, y además:

| Opción | Efecto |
| --- | --- |
| `--no-open` | No abre el navegador, solo muestra la dirección |

```sh
devutils markdown view README.md
```

La página solo se puede abrir desde este equipo y con la dirección que muestra, que lleva una clave distinta cada vez.

## Atajos: `dvu`

`dvu` es el mismo programa que `devutils` con un nombre más corto, y cada comando tiene un atajo de una sola palabra. La primera letra indica la utilidad, para que no choquen entre sí: `d` es Docker y `m`, Markdown. El nombre no es `du` porque ese comando ya existe en Linux (mide el uso de disco).

| Atajo | Comando completo |
| --- | --- |
| `dvu dps` | `devutils docker ps` |
| `dvu dlog` | `devutils docker logs` |
| `dvu dstart` | `devutils docker start` |
| `dvu dstop` | `devutils docker stop` |
| `dvu drestart` | `devutils docker restart` |
| `dvu drm` | `devutils docker rm` |
| `dvu dstat` | `devutils docker stats` |
| `dvu dsh` | `devutils docker shell` |
| `dvu dimg` | `devutils docker images` (también `dimg pull` y `dimg rm`) |
| `dvu dup` | `devutils docker up` |
| `dvu drun` | `devutils docker run` |
| `dvu dcomp` | `devutils docker compose` (`dcomp ls`, `dcomp up`…) |
| `dvu dclean` | `devutils docker clean` |
| `dvu dstatus` | `devutils docker engine status` |
| `dvu deng` | `devutils docker engine` (`deng start`, `deng stop`) |
| `dvu mhtml` | `devutils markdown html` |
| `dvu mview` | `devutils markdown view` |

Un atajo acepta las mismas opciones y argumentos que su comando completo y pide las mismas confirmaciones. Los dos nombres valen para todo: `devutils dps` y `dvu docker ps` también funcionan, y `dvu` solo abre el menú.

```sh
dvu dps -a
dvu dlog api -f --tail 50
dvu dstop                # elige qué contenedor detener, o todos
dvu dup                  # levanta el proyecto de la carpeta actual
dvu dclean --dry-run
dvu dstatus              # ¿está corriendo el motor?
dvu mhtml informe.md     # crea informe.html
dvu mview                # elige un documento y lo muestra
```

`dstat` es el consumo de los contenedores (`docker stats`); el estado del motor es `dstatus` (también vale `deng status`).

## El panel interactivo

Es el panel de Docker y se abre con `devutils docker`. Tiene tres pestañas:

- **Contenedores**: agrupados por proyecto de Compose, con la CPU de cada uno en vivo. Al seleccionar un contenedor se ven sus gráficas a la derecha; al seleccionar un proyecto, su carpeta y su estado.
- **Imágenes**: tamaño, si están en uso, descarga y eliminación.
- **Limpieza**: el plan de [`clean`](#devutils-docker-clean) y un asistente para elegir qué borrar.

Las gráficas del contenedor cubren el último minuto: la CPU es un área cuya escala se ajusta al consumo (puede pasar de 100 % si usa varios núcleos), la memoria un anillo con la parte usada de su límite, y la red y el disco dos líneas, continua para lo que entra o se lee y punteada para lo que sale o se escribe, con su propia escala. Se adaptan al tamaño de la terminal: a partir de unas 104 columnas se ven todas si hay altura suficiente; en 80×24 la memoria pasa a ser una barra y la red y el disco quedan en cifras; en 60 columnas hay una línea por métrica.

El panel es en blanco y negro, como el menú: la selección va en video inverso y los errores en negrita. Los logs conservan los colores que imprima el propio contenedor.

La barra inferior muestra siempre las teclas útiles para lo seleccionado; `?` abre la ayuda completa.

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
| `/` | Paleta de acciones: escribe parte del nombre de una acción o de un contenedor y pulsa `enter` |
| `?` | Ayuda completa |
| `esc` | Cerrar lo que esté abierto; si no hay nada abierto y el panel se abrió desde el menú, volver al menú (si hay una operación en curso, como una descarga, pregunta antes de cancelarla) |
| `q`, `ctrl+c` | Salir |

Dentro de la vista de logs: `↑`/`↓` y `pgup`/`pgdn` desplazan, `space` pausa y reanuda, `/` filtra, `G` va al final y `esc` o `q` vuelven. Dentro de la inspección: `↑`/`↓` eligen una variable de entorno, `v` muestra u oculta su valor y `esc` vuelve.

Si una acción de Compose falla, la última línea de error de Compose aparece en la barra de estado.

## La pantalla de Markdown

Se abre con `devutils markdown`. Lista los `.md` y `.markdown` de una carpeta y sus subcarpetas, los más recientes primero, y se escribe directamente para filtrar: varias palabras en cualquier orden, sin importar mayúsculas ni tildes (`sdd arq` encuentra `docs/sdd/02-arquitectura.md`). Se salta las carpetas ocultas y las que suelen tener archivos ajenos (`node_modules`, `vendor`, `dist`, `build`, `target` y `__pycache__`).

| Tecla | Acción |
| --- | --- |
| `↑`/`↓`, `pgup`/`pgdn` | Moverse por la lista (también con la rueda y con un clic) |
| `enter` | Ver el documento en el navegador; se pueden abrir varios |
| `ctrl+e` | Exportar junto al documento |
| `ctrl+d` | Exportar como entrega, con título, autor y fecha |
| `ctrl+o` | Elegir otra carpeta |
| `esc` | Borrar el filtro; sin filtro, volver al menú o salir |
| `ctrl+c` | Salir; si hay una exportación en curso, espera a que termine (otra vez `ctrl+c` sale sin esperar) |

Al salir se cierran las vistas: las páginas abiertas avisan de que ya no se actualizan. En la lista de carpetas salen primero las recientes, donde `enter` busca directamente; en las demás, `enter` entra, `ctrl+s` busca en la carpeta que se está mostrando y `esc` vuelve sin cambiar nada. Se recuerdan las diez últimas en `os.UserCacheDir()/devutils/markdown.json`.

### Qué se convierte

- El Markdown de GitHub: tablas, tareas, tachado, notas al pie y enlaces automáticos, además del código con colores. Los emojis escritos como `:smile:` se quedan así.
- Diagramas Mermaid, que añaden unos 3,5 MB a la página. Los dibuja el navegador, así que `html` no puede saber si uno tiene errores: conviene revisarlos antes con `view`, donde se avisa y se ve su código.
- Avisos (`> [!NOTE]` y los de Obsidian, también plegables), `==resaltado==` y enlaces `[[nota]]` e imágenes `![[imagen.png]]` de Obsidian. Se buscan por su nombre en toda la raíz, menos en las carpetas ocultas y en `node_modules`, `vendor`, `dist`, `build`, `target` y `__pycache__`: para esas, escribe la ruta (`![[build/imagen.png]]`).
- El HTML habitual en un documento (`<details>`, `<kbd>`, `<img>`, `<svg>`…), sin scripts ni estilos; de los vídeos, audios y páginas incrustadas se avisa, y también de las partes de un `<svg>` que la página no admite, como `<image>` o las animaciones. Cualquier otra etiqueta, como `<archivo>` o `List<String>`, se ve tal como está escrita, igual que una que se abre y no se cierra, o que está dentro del `<title>` de un `<svg>`.

Y lo que conviene saber:

- Los comentarios (`<!-- … -->` y `%%…%%`) **no** llegan a la página, porque suelen ser notas internas. Si no está claro dónde empieza o termina uno (por ejemplo, un `<!--` en mitad de un párrafo que sigue tras una línea en blanco, o un `%%` tras un número, que puede ser un porcentaje), se ve y hay un aviso: conviene leer los avisos antes de enviar la página.
- Lo que sobra en una fila con más celdas que el encabezado, o una nota al pie repetida o que el texto no menciona, no se ve (GitHub hace lo mismo), pero se avisa.
- Las fórmulas entre `$$` se ven como están escritas y se avisa. Las de un solo `$` se leen como texto normal, porque suele ser dinero o una variable.
- `![[nota]]` no incluye el contenido de la otra nota: queda su nombre y un aviso.
- Al exportar, los enlaces a archivos locales quedan como texto, porque quien reciba la página no los tiene.
- Las imágenes de internet no se descargan: sin conexión no se verán. Las de `file:///` se tratan como las del documento.

## Docker Desktop y motor nativo

devutils usa el mismo motor que el CLI de Docker. Lo decide así, en este orden: la variable `DOCKER_HOST`, el contexto activo (`docker context use …`) y, si no hay ninguno, el socket por defecto del sistema (`/var/run/docker.sock` en Linux, `npipe:////./pipe/docker_engine` en Windows). `devutils docker engine status` muestra cuál está usando.

### Con Docker Desktop

Si Docker Desktop está apagado, devutils lo arranca (`docker desktop start`) y espera a que responda. Docker Desktop abre su ventana cada vez que arranca, lo arranque quien lo arranque, salvo que desactives *Open Docker Dashboard when Docker Desktop starts* en Settings → General. Antes de arrancarlo, devutils lee esa opción (no la cambia) y, si sigue activada, avisa por stderr, o bajo el indicador de espera en el panel. Aun con la opción desactivada, Docker Desktop muestra su icono en la barra del sistema mientras corre, porque el motor vive dentro de su máquina virtual.

En Windows, devutils considera que el motor es de Docker Desktop si el contexto activo es suyo (por ejemplo `desktop-linux`) o si el socket es `docker_engine` o uno de los `dockerDesktop…`. Si otro motor usa el nombre `docker_engine`, no puede distinguirlo y lo trata como Docker Desktop.

### Con el motor nativo (sin Docker Desktop)

En Linux, devutils funciona igual con Docker Engine instalado directamente (el paquete `docker-ce`, sin máquina virtual). Lo único que cambia es que no puede arrancar ni detener ese motor, porque haría falta `sudo`; en su lugar muestra el comando que hay que ejecutar.

Para pasar a él:

```sh
# 1. Instalar el motor (el repositorio de Docker para Ubuntu tiene que estar configurado)
sudo apt-get update
sudo apt-get install docker-ce containerd.io docker-buildx-plugin docker-compose-plugin

# 2. Permiso para usar el socket sin sudo (después, cerrar sesión y volver a entrar)
sudo usermod -aG docker $USER

# 3. Opcional: que no corra desde el arranque del equipo, sino que despierte al primer uso
sudo systemctl disable docker.service
sudo systemctl enable --now docker.socket

# 4. Usarlo en lugar de Docker Desktop
docker context use default
devutils docker engine status
```

Con el paso 3, el primer comando de devutils (o de `docker`) despierta el motor sin `sudo` y tarda un par de segundos más; si tarda más de 3 segundos en responder, ese primer comando falla y basta con repetirlo.

Los contenedores, imágenes y volúmenes de Docker Desktop viven en su máquina virtual y el motor nativo no los ve. Los dos motores pueden convivir: `docker context use desktop-linux` vuelve a Docker Desktop y `docker context use default` usa el nativo. Para llevar un volumen con datos (por ejemplo, una base de datos) de uno a otro:

```sh
v=nombre_del_volumen
docker --context desktop-linux run --rm -v $v:/v -v "$PWD":/b alpine tar czf /b/$v.tgz -C /v .
docker --context default volume create $v
docker --context default run --rm -v $v:/v -v "$PWD":/b alpine tar xzf /b/$v.tgz -C /v
```

Las imágenes no hace falta copiarlas: se vuelven a descargar o se construyen con `devutils docker compose up <proyecto> --build`.

Si el socket existe pero tu usuario no tiene permiso para abrirlo (por ejemplo, justo después del paso 2 sin haber vuelto a iniciar sesión), devutils lo dice así (`sin permiso`) en vez de tratar el motor como apagado, y no intenta arrancar nada.

### En Windows sin Docker Desktop

Con `docker-ce` instalado dentro de WSL2 hay dos opciones:

- **Usar la versión Linux de devutils desde WSL** (la más sencilla). Funciona como se explica en el apartado anterior.
- **Usar `devutils.exe` contra ese motor**, si lo tienes expuesto a Windows por TCP sin TLS o por un *named pipe*. Se indica con un contexto o con `DOCKER_HOST`:

```powershell
$env:DOCKER_HOST = "tcp://localhost:2375"
devutils docker engine status
```

Con la segunda opción, ten en cuenta:

- devutils no arranca ni detiene ese motor: si está apagado, pide que lo inicies por tu cuenta y no toca Docker Desktop. Lo mismo pasa si llegas a Docker Desktop por TCP, porque la dirección no dice de quién es el motor.
- Compose, `run` y `shell` necesitan además `docker.exe` (y su plugin de Compose) en Windows.
- Quien pueda conectarse a un puerto TCP sin TLS controla el motor por completo. Haz que escuche solo en `127.0.0.1`.

## Configuración

El archivo es opcional. Su ubicación es `os.UserConfigDir()/devutils/config.toml`:

- Linux: `~/.config/devutils/config.toml`
- Windows: `%AppData%\devutils\config.toml`

Ejemplo con todas las claves y sus valores por defecto:

```toml
[engine]
# Arranca Docker Desktop si está apagado.
autostart = true

[ui]
# Cada cuánto se actualiza el panel.
refresh_interval = "1s"
# Por ahora solo existe "default".
theme = "default"
# Shell para «shell» y la tecla s; vacío = bash si existe, si no sh.
shell = ""

[markdown]
# Autor de las entregas cuando el documento no lo dice.
author = ""

[compose.projects]
# Proyectos que devutils conoce aunque no tengan contenedores, además de los
# registrados con «compose add». Clave = nombre del proyecto en Compose.
nexus_soft = "/home/usuario/proyectos/nexus_soft"
```

En `[compose.projects]` la clave tiene que ser el nombre del proyecto tal como lo usa Compose, porque devutils lo pasa con `docker compose -p <nombre>`: con otro nombre, Compose crearía un proyecto paralelo con volúmenes vacíos en vez de manejar el existente. Ese nombre es, en este orden, `COMPOSE_PROJECT_NAME` del archivo `.env` de la carpeta, la clave `name:` del archivo compose (la del override gana a la del archivo base) o el nombre de la carpeta (en minúsculas y solo con letras, números, `-` y `_`). `compose add` lo calcula solo siguiendo esas mismas reglas; si `name:` usa variables (`${…}`), toma el nombre de la carpeta.

Las variables de entorno tienen prioridad sobre el archivo, y las opciones de la línea de comandos sobre ambos:

| Variable | Clave equivalente |
| --- | --- |
| `DEVUTILS_ENGINE_AUTOSTART` | `engine.autostart` (`true` o `false`) |
| `DEVUTILS_UI_REFRESH_INTERVAL` | `ui.refresh_interval` (por ejemplo `500ms`, `2s`) |
| `DEVUTILS_UI_THEME` | `ui.theme` |
| `DEVUTILS_UI_SHELL` | `ui.shell` |
| `DEVUTILS_MARKDOWN_AUTHOR` | `markdown.author` |

Los proyectos añadidos con `compose add` se guardan aparte, en `os.UserCacheDir()/devutils/projects.json` (en Linux, `~/.cache/devutils/projects.json`).

## Códigos de salida

| Código | Significado |
| --- | --- |
| `0` | Todo bien |
| `1` | Error general (por ejemplo, el motor no responde o una acción falló) |
| `2` | Error de uso: opciones inválidas, contenedor inexistente o ambiguo, falta `--yes` sin terminal |
| `130` | Interrumpido con Ctrl+C (en `markdown view` es la forma normal de terminar: código `0`) |

## Desarrollo

```sh
make build              # ./devutils
make install            # devutils, dvu y su autocompletado de bash, en ~/.local
make build-windows      # dist/devutils.exe y dist/dvu.exe
make test               # pruebas unitarias (usan dobles, no necesitan Docker)
make test-integration   # pruebas contra un motor real: necesitan Docker corriendo
make lint               # go vet y staticcheck
make clean              # borra el binario y dist/
```

`make lint` ejecuta staticcheck con `go run`, así que no hay que instalarlo; la configuración está en `staticcheck.conf`. El código (nombres y comentarios) está en inglés y todo lo que ve el usuario, en español.

Organización del código:

| Carpeta | Contenido |
| --- | --- |
| `cmd/devutils` | Punto de entrada: conecta las dependencias reales y traduce el error a código de salida |
| `internal/cli` | Comandos de Cobra (uno o dos archivos por grupo de comandos) |
| `internal/docker` | Lógica de Docker: la interfaz `Service`, su implementación con el SDK de Moby, endpoint, arranque del motor, Compose, plan de limpieza |
| `internal/docker/dockertest` | Doble de `Service` para las pruebas |
| `internal/tui` | Tema, menú y componentes reutilizables de la interfaz de terminal |
| `internal/tui/braille` | Lienzo de puntos braille que comparten el menú y las gráficas |
| `internal/tui/dockerui` | El panel de Docker |
| `internal/tui/markdownui` | La pantalla de Markdown |
| `internal/markdown` | Conversión de Markdown a HTML, página, exportación y búsqueda de documentos |
| `internal/markdown/preview` | Servidor local de la vista en el navegador |
| `internal/config` | Lectura de `config.toml` y de las variables `DEVUTILS_*` |
| `internal/output` | Impresión de tablas, JSON y formatos (tamaños, porcentajes) |
| `internal/exitcode` | Códigos de salida |
