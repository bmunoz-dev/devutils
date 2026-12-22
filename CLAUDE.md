# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Qué es

`devutils` es un CLI/TUI en Go (Cobra + Bubble Tea v2) que reunirá varias utilidades; hoy existen la de Docker y la de Markdown → HTML, y las demás aparecen en el menú como «próximamente» (`internal/cli/menu.go`). Es también un proyecto para que bmunoz aprenda Go leyéndolo: el código debe ser claro y con comentarios que expliquen el porqué. El diseño y sus decisiones están en `docs/superpowers/specs/`; el README documenta cada comando, opción y tecla.

## Comandos

```sh
make build              # ./devutils, con la versión tomada de git
make install            # devutils y el enlace dvu, en ~/.local/bin
make build-windows      # dist/devutils.exe y dist/dvu.exe
make test               # pruebas unitarias, sin Docker
make test-integration   # necesita un motor de Docker corriendo; descarga alpine
make lint               # go vet (también con el tag integration) y staticcheck

go test ./internal/cli -run TestPs_JSON -v   # una sola prueba
go test ./internal/cli/ -update              # regenera los golden de internal/cli/testdata
```

## Arquitectura

Capas: `cmd/devutils` (solo conecta dependencias reales y convierte el error en código de salida) → `internal/cli` (comandos Cobra) e `internal/tui` (Bubble Tea) → `internal/docker` e `internal/markdown` (dominio).

- **`docker.Service` es la frontera con el motor.** CLI y TUI dependen de esa interfaz, nunca del SDK de Moby, que solo se importa en `engine.go` y `engine_convert.go`. Al añadir un método hay que implementarlo en `Engine` y en `dockertest.Fake`.
- **Dos vías hacia Docker.** El SDK cubre contenedores, stats, logs, imágenes y prune. Compose, `docker run`, la shell interactiva y el arranque de Docker Desktop lanzan procesos a través de `docker.Runner`. `ResolveEndpoint` elige el motor (`DOCKER_HOST` → contexto activo → socket por defecto) y ese mismo `Endpoint` alimenta ambas vías; no crear clientes ni procesos que se lo salten.
- **`cli.Deps` inyecta todo lo externo** (streams, entorno, TTY, rutas, `GOOS`, tiempos de espera). Las pruebas de comandos usan `newHarness` (`docker_test_helpers_test.go`), que lo rellena con dobles; un comando no debe leer `os.*` directamente.
- **Atajos (`internal/cli/shortcuts.go`).** `dvu` es el mismo binario con otro nombre (`ProgramName` mira `argv[0]`). Cada subcomando de `docker` tiene un atajo en la raíz con el prefijo `d` (`dps`, `dlog`…), creado con el mismo constructor; al añadir un subcomando hay que darle el suyo. Los de `markdown` usan la `m` (`mhtml`, `mview`); cada utilidad tiene su propia letra.
- **`dockerEnv` (`internal/cli/docker.go`) es el contexto de cada comando.** `connect()` carga la config y crea `Service` y `Runner` sin comprobar el motor; `ready()` además lo arranca si está permitido. `resolveOne`/`resolveAll` traducen nombres parciales a contenedores antes de tocar nada.
- **Autocompletado (`internal/cli/complete.go`).** Los argumentos se sugieren con `ValidArgsFunction` en el constructor de cada comando, así que el atajo lo hereda. Nunca arranca el motor ni muestra errores.
- **Panel (`internal/tui/dockerui`).** `Panel` es el modelo raíz, un puntero que `Update` modifica en el sitio. Todo trabajo con el motor va en un `tea.Cmd` y vuelve como mensaje de `msgs.go`; el estado solo se toca desde `Update`. Los mensajes con campo `gen` permiten ignorar respuestas tardías de una petición o un stream ya reemplazado: mantener ese patrón al añadir cargas asíncronas. `App` envuelve al panel con una pantalla de espera solo si el motor está apagado al abrir.
- **Gráficas (`internal/tui/components/charts.go`, `internal/tui/dockerui/metrics.go`).** Las primeras son funciones puras que devuelven líneas sin estilo, dibujadas sobre `internal/tui/braille`; `metricLines` elige la distribución según el espacio. El tema es en blanco y negro: todo estado debe entenderse por una palabra o una forma, no por un color.
- **Markdown (`internal/markdown`).** `Convert` es la única conversión: la exportación (`export.go`) y la vista (`preview/server.go`) solo le pasan `Options` distintas para resolver imágenes y enlaces, así que lo que se ve es lo que se envía. Lo que no se puede convertir añade un `Warning` con `Type` estable (sale en `--json`); nunca se descarta en silencio. Los títulos reciben identificadores como los de GitHub (`ids.go`), no los de goldmark, que quita las tildes; los de la propia página llevan una mayúscula (`Content`, `Live`) para no coincidir con ninguno.
- **Comentarios y HTML del documento (`delimited.go`, `rawhtml.go`).** Un error aquí borra texto o muestra una nota privada, así que ante la duda se muestra el texto y se avisa. El HTML va por lista de etiquetas admitidas y se limpia en tres pasos (`read`, `pair`, `write`): una etiqueta que no tiene pareja es una palabra, y sale como texto. Lo que hay dentro de una imagen acaba en un atributo, así que `plainAlts` lo deja solo en texto. Los casos que ya fallaron están en `loss_test.go`.
- **Un `.md` puede ser ajeno.** Toda lectura pasa por `Source`, limitada a la raíz con `os.Root`; no abrir rutas del documento de otra forma. La página lleva una CSP que solo permite los scripts de `assets/` por su hash (`contentPolicy`): un script nuevo se añade en `RenderPage`, y no se usan manejadores `onclick` ni `unsafe-inline`. La vista añade únicamente `connect-src 'self'`.
- **Vista en vivo (`internal/markdown/preview`).** Servidor en 127.0.0.1 con clave en la ruta. Los cambios se detectan mirando fecha y tamaño, no con avisos del sistema; `live.js` pide `?part=1` y sustituye el contenido, por lo que lo que `page.js` y `diagrams.js` hacen al cargar debe poder repetirse sobre el contenido nuevo.
- **Pantalla de Markdown (`internal/tui/markdownui`).** Recibe sus acciones como funciones en `Deps` (`internal/cli/markdown_panel.go`). Mismo patrón que el panel de Docker: trabajo en `tea.Cmd`, mensajes con `gen`. Las letras son del buscador, así que las acciones llevan `ctrl`.
- **Menú raíz (`internal/tui/menu.go`, `menu_view.go`).** `layout()` elige entre telaraña, lista y texto según el tamaño; `labels()` da la posición de cada opción y la comparten el dibujo y el ratón. La telaraña tiene cinco nudos colocados a mano en `webKnots`: al añadir una utilidad hay que colocar el suyo, o el menú pasa a texto. La araña (`spider.go`) se dibuja sobre `canvas.go`, que añade tintas al lienzo braille, y solo pide ticks mientras camina.
- **Proyectos de Compose (`projects.go`).** `DiscoverProjects` combina las etiquetas de los contenedores, el registro `projects.json` en la caché del usuario y la config, en ese orden de prioridad; así un proyecto bajado sigue visible. Siempre se ejecuta `docker compose -p <nombre>`, por lo que un nombre mal calculado crearía un proyecto paralelo con volúmenes vacíos: `composeProjectName` replica las reglas de Compose.
- **Limpieza (`clean.go`).** Primero se construye un `CleanPlan` que solo lee, se muestra y se confirma. El valor por defecto es conservador; los volúmenes con nombre exigen elección explícita.

## Convenciones

- Nombres y comentarios del código en inglés; todo lo que ve el usuario (mensajes, errores, ayuda) en español. Cobra genera textos en inglés, que `root.go` traduce; usar `usageErrorf`, `noArgs` y `needArgs` en vez de los validadores de Cobra.
- Datos por stdout; mensajes, progreso y errores por stderr. Escribir a través de `output.Printer` y `dockerEnv.info` (respeta `--quiet`).
- `--json` es un contrato estable: claves en `snake_case` y listas vacías como `[]`, nunca `null`.
- Códigos de salida en `internal/exitcode`: 0, 1, 2 (`UsageError`) y 130 (cancelación).
- Las acciones destructivas muestran lo afectado y piden confirmación; sin terminal y sin `--yes` fallan con código 2.
- Debe compilar para Linux y Windows sin cgo. devutils nunca ejecuta `sudo`: con el motor nativo muestra el comando para que lo ejecute el usuario.
- Un cambio en comandos, opciones, teclas o configuración se refleja también en el README.
