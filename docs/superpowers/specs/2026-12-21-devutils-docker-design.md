# Diseño: devutils (base común + helper de Docker)

## Context

bmunoz quiere un CLI propio en `/home/bmunoz/personal/cli-devUtils/` que reúna cinco utilidades de desarrollo: conversor Markdown→HTML, generador de tests unitarios, helper de Docker, monitor de rendimiento y analizador de logs. Lo que busca es dejar de escribir comandos largos y tener una experiencia interactiva a su gusto. Las herramientas existentes (lazydocker, ctop) le parecen poco interactivas. Además es un proyecto personal para aprender Go, así que el código debe quedar claro y bien estructurado, no solo funcionar. Son cinco proyectos distintos. Se acordó construir primero la **base común** y luego las utilidades una a una, empezando por el **helper de Docker**. Este documento cubre solo esas dos piezas; las otras cuatro tendrán su propio diseño.

## Intención y objetivos

- Un solo binario `devutils` que en Linux y Windows se use de dos formas. **Interactiva**: `devutils` sin argumentos abre un menú, y `devutils docker` abre el panel. **Directa**: subcomandos cortos para scripts, por ejemplo `devutils docker logs api -f`.
- Helper de Docker:
  - Ver en vivo CPU, memoria, red y disco de cada contenedor, sin abrir Docker Desktop.
  - Hacer con una tecla o un asistente lo que hoy exige comandos largos.
- Código didáctico: capas claras, nombres explícitos y tests, para que bmunoz aprenda Go leyéndolo y extendiéndolo.

### No objetivos (por ahora)

- Las otras cuatro utilidades. Solo se deja el hueco en el menú y en la estructura.
- Gestionar Docker remoto (contextos SSH/TCP), Swarm, Kubernetes, redes y build de imágenes desde un Dockerfile.
- Historial persistente de métricas. Las gráficas muestran solo la ventana reciente que guarda la memoria del programa.
- Distribución pública: instaladores, Homebrew o Scoop. Basta con `go install` o el binario compilado para Linux y Windows.

### Anti-objetivos (sería un fracaso aunque funcione)

- Que se sienta tan poco interactivo como lazydocker o ctop: pantallas que obligan a memorizar teclas, sin ayuda visible ni confirmaciones claras.
- Que solo funcione bien en Linux.
- Que borre algo (contenedor, imagen, volumen) sin pedir confirmación y sin mostrar antes qué se borra y cuánto espacio libera.
- Que la lógica quede mezclada con la interfaz al punto de que no se pueda testear ni reutilizar en el monitor de rendimiento.

## Restricciones

- **Plataformas**: Linux (Ubuntu 24.04, el equipo de bmunoz) y Windows (Windows Terminal; Docker Desktop o el motor de Docker en WSL2 expuesto por named pipe). Todo debe compilarse con `GOOS=linux` y `GOOS=windows` sin cgo.
- **Go**: el equipo tiene Go 1.22.2 de apt, que es viejo para las librerías actuales. Se declara en `go.mod` la versión que exijan las dependencias, y `GOTOOLCHAIN=auto` (el valor por defecto) descarga ese toolchain solo. Se recomienda además instalar el Go actual desde go.dev.
- **Docker** en el equipo: Engine 29.10 y Compose v5.8. Hay unos 15 proyectos con `docker-compose.yml` entre `~/personal` y `~/Documents/work/repos`.
- Se requiere el CLI `docker` en el PATH para Compose y el shell interactivo. Si falta, esas acciones se deshabilitan con un mensaje claro y el resto sigue funcionando.
- Convenciones CLI de la investigación previa (ver Anexo): datos por stdout y mensajes por stderr, `--json`, `NO_COLOR`, códigos de salida 0/1/2/130, config XDG (en Windows `%AppData%`), confirmación antes de destruir y `--yes` para scripts.

## Enfoques considerados

**Lenguaje.** Se evaluaron Go, Rust, TypeScript y Python. **Elegido: Go + Cobra** (decisión de bmunoz). Da un binario único, cross-compila a Windows sin esfuerzo y tiene el ecosistema de TUI más maduro (Charm).

**Estilo de interacción.** Se evaluaron tres estilos: (A) menús guiados paso a paso; (B) panel en vivo con gráficas, teclas y mouse; (C) buscador de acciones. **Elegido por bmunoz: B + A + C.** El panel es la pantalla principal. Los asistentes paso a paso se usan en acciones de varios pasos (levantar un proyecto, limpieza). El buscador se abre con `/` dentro del panel.

**Conexión con Docker.** Se evaluaron tres opciones:
1. **Mixto (elegido por bmunoz).** El SDK oficial de Docker para Go se usa para listar, stats en vivo, logs, start/stop/restart/remove, imágenes y prune. El CLI `docker compose …` se usa para las operaciones de Compose, y `docker exec -it` (suspendiendo la TUI) para el shell.
2. Solo CLI (`docker … --format json`). Tiene menos código, pero las gráficas salen por sondeo, a saltos, y el programa depende de parsear la salida de texto.
3. Solo librerías Go, incluida la de Compose. Trae muchas dependencias inestables y obliga a implementar a mano el TTY interactivo en Windows.

## Decisiones de diseño

### Comandos (Cobra)

```
devutils                      → menú interactivo con las utilidades (solo Docker activa; el resto "próximamente")
devutils docker               → panel interactivo
devutils docker ps            [--all] [--json]
devutils docker logs <ctr>    [-f] [--since 10m] [--grep texto]
devutils docker start|stop|restart|rm <ctr...>  [--yes]
devutils docker shell <ctr>   [--cmd bash]          (por defecto prueba bash y luego sh)
devutils docker stats         [--json]              (instantánea; el panel es la vista en vivo)
devutils docker compose ls    [--json]
devutils docker compose up|down|restart|build|logs <proyecto>
devutils docker images        [--json]
devutils docker images rm <img...> [--yes]
devutils docker images pull <img>
devutils docker compose add <carpeta>
devutils docker clean         [--images] [--volumes] [--named-volumes] [--build-cache] [--dry-run] [--yes]
devutils docker engine start|stop|status
devutils completion bash|zsh|fish|powershell
devutils version
```

`<ctr>` acepta un nombre parcial (`api` → `nexus_soft-api-1`). Si coincide con varios contenedores y hay TTY, se pregunta cuál. Sin TTY, falla con código 2 y lista los candidatos.

### Proyectos Compose "desde cualquier carpeta"

Los contenedores creados por Compose llevan etiquetas (`com.docker.compose.project`, `…project.working_dir`, `…project.config_files`). Con ellas se descubren solos todos los proyectos que alguna vez se levantaron, junto con su carpeta y sus archivos (incluidos los overrides, como en odoo-custom-addons). Para los que nunca se levantaron, la config admite una lista `compose.projects` de nombre → carpeta. Las operaciones se ejecutan como `docker compose -p <nombre> -f <archivos…> <acción>` con el directorio de trabajo del proyecto.

### Panel interactivo (Bubble Tea)

```
┌ devutils · docker ──────────────────────────── / buscar ─┐
│ CONTENEDORES  IMÁGENES  LIMPIEZA                         │
│ ▼ nexus_soft             │ nexus_soft-api-1   ● running  │
│   ▶ api       ●  12%     │ CPU  ▁▂▃▅▇▅▃▂▁▂▃  12%         │
│     db        ●   3%     │ MEM  ▅▅▅▅▆▆▆▆▆▆▆  312/2048 MB │
│ ▶ odoo-custom ○          │ NET  ↓ 1.2 MB/s  ↑ 80 KB/s    │
│   sueltos                │ DISK r 0 B/s  w 40 KB/s       │
│     redis     ●   1%     │ Puertos 3000→3000  Img node:22│
├──────────────────────────┴───────────────────────────────┤
│ l logs · r reiniciar · s shell · x detener · u/d up/down │
│ proyecto · i inspeccionar · ? ayuda · q salir            │
└──────────────────────────────────────────────────────────┘
```

- **Pestañas**: Contenedores, agrupados por proyecto Compose, con los sueltos al final; Imágenes, con tamaño y uso; Limpieza, con el espacio recuperable por categoría y lo que se borraría.
- **Barra inferior** siempre visible con las teclas del contexto actual, y `?` para la ayuda completa. Funciona con mouse: clic para seleccionar y rueda para desplazarse.
- **Logs**: vista a pantalla completa con seguimiento en vivo, pausa, filtro por texto y salto al final.
- **Inspeccionar**: puertos, variables de entorno (con los valores que parecen secretos ocultos), volúmenes, red y comando.
- **Asistentes (Huh)**: para levantar o bajar un proyecto (elegir proyecto, con o sin build, seguir logs al terminar) y para la limpieza (marcar categorías, ver qué se borra y su tamaño, confirmar).
- **Buscador `/`**: búsqueda difusa sobre acciones y contenedores, por ejemplo "reini api" para reiniciar nexus_soft-api.
- **Acciones destructivas**: siempre piden confirmación, con lo afectado a la vista.
- **Gráficas**: sparklines con los últimos ~60 s. Salen del stream de stats del SDK, una goroutine por contenedor en ejecución, y se cancelan al salir o al detenerse el contenedor.

### Arquitectura del código

```
cli-devUtils/
├── cmd/devutils/main.go        # solo arranca y traduce errores a código de salida
├── internal/cli/               # comandos Cobra (root, docker/*, completion, version)
├── internal/docker/            # dominio: tipos (Container, Project, Image, Stats) + servicio
│   ├── service.go              # interfaz que usa la UI y los comandos
│   ├── engine.go               # implementación con el SDK oficial
│   ├── compose.go              # implementación con el CLI docker compose
│   └── match.go                # resolución de nombres parciales
├── internal/tui/               # Bubble Tea: app raíz, menú principal, estilos compartidos
│   ├── components/             # sparkline, tabla, barra de ayuda, confirmación, buscador (reutilizables)
│   └── dockerui/               # panel, pestañas, vista de logs, asistentes
├── internal/output/            # salida humana vs --json, colores, detección de TTY y NO_COLOR
├── internal/config/            # carga con precedencia flags > env (DEVUTILS_*) > archivo > defaults
└── docs/
```

La TUI y los comandos dependen solo de la interfaz `docker.Service`, nunca del SDK directamente. Esto permite testearlos con una implementación falsa, y el monitor de rendimiento reutilizará `tui/components`.

### Configuración

Archivo `config.toml` en `os.UserConfigDir()/devutils/`: `~/.config/devutils/` en Linux y `%AppData%\devutils\` en Windows. Contiene los proyectos Compose extra, el intervalo de refresco, el tema de colores y el shell por defecto. Sin el archivo, todo funciona con valores por defecto.

### Pruebas

- Unitarias: resolución de nombres, agrupación por proyecto, cálculo de CPU% y tasas de red/disco, armado de los comandos `docker compose`.
- Comandos Cobra contra un `docker.Service` falso, comparando stdout, stderr y código de salida (golden files).
- TUI: tests de los modelos Bubble Tea (enviar mensajes y teclas y verificar el estado y la vista) con `teatest`.
- Integración opcional, con la etiqueta `integration`, contra el Docker real usando un contenedor de prueba desechable.
- CI local: `go vet`, `staticcheck`, `go test ./...` y cross-compilación a `windows/amd64`.

### Decisiones tras la revisión (mías; bmunoz puede corregirlas)

- **Conexión al motor**: el SDK no lee el contexto activo de Docker. En este equipo el contexto activo es `desktop-linux` (`~/.docker/desktop/docker.sock`) y `/var/run/docker.sock` no existe. devutils resuelve el endpoint en este orden:
  1. `DOCKER_HOST`;
  2. el contexto activo (`currentContext` de `~/.docker/config.json` y los metadatos en `~/.docker/contexts/meta/`);
  3. el valor por defecto de la plataforma.

  Pasa ese mismo endpoint al SDK y, con `--context`/`DOCKER_HOST`, a los `docker compose` y `docker exec` que lance, para que los dos hablen con el mismo motor. Esto es resolver el motor local, no gestionar contextos remotos.
- **Arranque automático del motor** (pedido por bmunoz: "que ejecutando un comando se active Docker y tenga acceso a los contenedores", sin abrir Docker Desktop):
  - Si el motor no responde al ping, `devutils docker` (panel y comandos directos) lo arranca solo y muestra el progreso: spinner en la TUI y mensajes por stderr sin TTY. Espera hasta que el ping responda, con un timeout de unos 90 s.
  - Método:
    - Con un contexto de Docker Desktop, en Linux y Windows: `docker desktop start` (CLI de Desktop), que arranca el motor sin abrir el panel gráfico si la opción de abrir el Dashboard al iniciar está desactivada; el README lo indica.
    - Fallback en Linux: `systemctl --user start docker-desktop`.
    - Con Docker Engine nativo (servicio de sistema que necesita sudo): no se intenta. Se muestra el comando `sudo systemctl start docker` para que bmunoz lo ejecute.
    - En Windows, sin contexto de Desktop, solo se usa `docker desktop` si el socket es `docker_engine` o `dockerDesktop*`. Con cualquier otro motor (por ejemplo, `docker-ce` en WSL2 por TCP) no se intenta y se pide iniciarlo a mano: encender o apagar Desktop actuaría sobre un motor distinto. (Corregido el 2026-12-22; antes se usaba Desktop siempre.)
  - Configurable con `engine.autostart` (por defecto `true`) y el flag `--no-start`.
  - Comandos explícitos `devutils docker engine start|stop|status`. `stop` sirve para liberar la RAM de la VM de Desktop al terminar.
- **Limpieza**: el valor por defecto es conservador.
  - `devutils docker clean` sin flags ofrece solo lo seguro: contenedores detenidos, imágenes colgantes (dangling), caché de build y redes sin uso.
  - `--images` amplía a todas las imágenes sin contenedor.
  - `--volumes` solo incluye volúmenes anónimos sin uso. Los volúmenes con nombre (donde viven las bases de datos) solo se borran eligiéndolos uno por uno en el asistente, o con `--named-volumes`, y siempre con confirmación aparte.
  - Se añade `--build-cache` a los flags.
- **Proyectos Compose bajados**: además del descubrimiento por etiquetas y la lista manual `compose.projects`, devutils recuerda en `os.UserCacheDir()/devutils/projects.json` cada proyecto que ha visto (nombre, carpeta, archivos). Así un `down` no lo hace desaparecer del panel, que lo muestra como "bajado". Se añade `devutils docker compose add <carpeta>` para registrar uno a mano. No es historial de métricas.

### Decisiones de bmunoz tras la revisión

- **Entrega**: todo implementado. bmunoz lo lee por su cuenta después, así que el código debe ser autoexplicativo y con comentarios donde aporten.
- **Idioma del código**: todo en inglés (nombres y comentarios). La interfaz, los mensajes y la ayuda de los comandos van en español.
- **Windows**: su PC con Docker Desktop, `devutils.exe` en Windows Terminal y los proyectos en el disco de Windows. bmunoz hace allá las pruebas del paso 5 de verificación. No hace falta traducir rutas WSL. Se soportan solo contenedores Linux; con contenedores Windows, las métricas que no existen se muestran como "n/d".

## Lo que queda a criterio de quien implemente

- Versiones exactas de las librerías: el módulo actual del SDK de Docker (`github.com/moby/moby/client` o `github.com/docker/docker/client`, según cuál esté vigente) y las versiones estables de Bubble Tea, Bubbles, Lip Gloss y Huh. También si las sparklines se hacen a mano (recomendado, por lo didáctico) o con una librería.
- La paleta de colores concreta y los atajos de teclado exactos fuera de los mostrados.
- La ruta del módulo Go (`github.com/<usuario>/devutils`); confirmar el usuario de GitHub con bmunoz al iniciar.
- Inicializar git en la carpeta y copiar este diseño a `docs/superpowers/specs/2026-12-21-devutils-docker-design.md`.

## Pasos tras aprobar este diseño

1. `git init` en `cli-devUtils/` y copiar este documento a `docs/superpowers/specs/2026-12-21-devutils-docker-design.md`.
2. Escribir el plan de implementación detallado (skill writing-plans), con estos hitos:
   1. esqueleto Cobra, salida y config;
   2. `docker.Service`, resolución de contexto y arranque del motor;
   3. comandos directos;
   4. componentes TUI;
   5. panel y pestañas;
   6. asistentes y buscador;
   7. Compose;
   8. limpieza;
   9. pulido y cross-compile.
3. Implementarlo completo con tests y verificar con los pasos de abajo.

## Verificación de punta a punta

0. Con Docker Desktop apagado, `devutils docker ps` lo arranca solo, sin abrir la ventana, y lista los contenedores. `devutils docker engine stop` lo apaga.
1. `go build ./... && GOOS=windows go build ./cmd/devutils` compila sin errores.
2. `go test ./...` en verde.
3. Con uno de los proyectos reales levantado (por ejemplo nexus_soft):
   - `devutils docker` muestra el proyecto agrupado con gráficas que se mueven.
   - `l` abre los logs en vivo.
   - `s` abre un shell y al salir vuelve al panel.
   - `r` reinicia el contenedor tras confirmar.
4. Comandos directos:
   - `devutils docker ps --json | jq` produce JSON válido sin mensajes mezclados.
   - `devutils docker clean --dry-run` lista lo que se borraría sin borrar nada.
5. En Windows (equipo o VM con Docker Desktop): el binario `.exe` abre el panel en Windows Terminal y muestra stats.

## Anexo: resumen de la investigación sobre CLIs

- **Capas**: entrada mínima, parseo/ruteo (Cobra), comandos delgados, dominio sin dependencias de la terminal, adaptadores (fs, red, procesos), presentación (humana/JSON) y configuración por precedencia.
- **Lenguajes**: Go (binario único, kubectl/gh/docker), Rust (máximo rendimiento, ripgrep/uv), TypeScript (velocidad de desarrollo, ecosistema npm), Python (prototipos y tooling interno).
- **Buenas prácticas** (clig.dev, POSIX/GNU, 12-Factor CLI):
  - Convenciones `-h/--help`, `--version`, `--dry-run`, `--yes`, `-q/-v`.
  - Datos por stdout y mensajes por stderr; colores solo con TTY; respetar `NO_COLOR`; ofrecer `--json`.
  - Errores accionables y códigos de salida estándar; manejo de Ctrl+C.
  - Rutas XDG; secretos nunca por flag.
  - Arranque rápido.
  - Pruebas en tres niveles.
  - Semver, tratando flags y salida JSON como contrato.
  - Autocompletado y comando `doctor`.
