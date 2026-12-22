# Markdown → HTML: plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Convertir un `.md` en un solo `.html` para enviar, y verlo en el navegador mientras se edita, desde la terminal o desde el menú.

**Architecture:** `internal/markdown` convierte bytes en un `Document` y lo envuelve en una página; no conoce la terminal. `internal/markdown/preview` sirve esa misma página en `127.0.0.1` y avisa de los cambios por SSE. `internal/cli` y `internal/tui/markdownui` son dos entradas sobre esas piezas.

**Tech Stack:** Go 1.27, goldmark v1.8.8, chroma v3.1.1, `go.abhg.dev/goldmark/wikilink` v0.6.0, `go.abhg.dev/goldmark/frontmatter` v0.3.0, `golang.org/x/net/html`, Cobra, Bubble Tea v2, Mermaid 11 incrustado.

**Spec:** `docs/superpowers/specs/2026-12-22-devutils-markdown-design.md`

## Global Constraints

- Nombres y comentarios en inglés, explicando el porqué; textos visibles en español. Errores de uso con `usageErrorf`, `noArgs` o `needArgs`.
- Datos por stdout; mensajes y avisos por stderr. `--json` en `snake_case`, listas vacías como `[]`.
- Compila para Linux y Windows sin cgo. Ninguna conversión usa la red.
- Los comandos nuevos no usan `dockerEnv` ni tocan Docker. Lo externo entra por `cli.Deps`; un comando no lee `os.*` directamente.
- Fórmulas fuera. Los comentarios `<!-- -->` y `%%…%%` nunca llegan al HTML.
- La TUI es en blanco y negro y todo su estado se toca desde `Update`.
- Rama `feat/markdown-html`, un commit por tarea, sin coautor. `.claude/` y `skills-lock.json` ya están en el índice y no se incluyen: confirmar siempre con rutas (`git commit -m … -- <rutas>`).

## Review Focus

- Títulos con tildes o repetidos: `[ver](#instalación)` debe llegar al título «Instalación», y el segundo «Notas» debe ser `notas-1`, como en GitHub. goldmark por sí solo quita las tildes. Prueba en la tarea 1.
- Imagen puesta como `<img src="img/x.png">` en HTML: se incrusta y avisa igual que `![](img/x.png)`. Prueba en la tarea 4.
- Archivo hecho en Windows (BOM y CRLF): el frontmatter y el primer título se reconocen. Prueba en la tarea 1.
- Rutas con espacios, tildes o `%20`: imágenes, enlaces y wikilinks se resuelven. Pruebas en las tareas 2, 4 y 5.
- Archivo que no es UTF-8: error claro con el nombre del archivo, sin HTML con símbolos rotos. Prueba en la tarea 1.

## Archivos

| Ruta | Responsabilidad |
|---|---|
| `internal/markdown/convert.go`, `ids.go`, `codeblock.go` | `Convert`, identificadores de títulos, código con chroma |
| `internal/markdown/page.go`, `assets/` | plantilla, encabezado, índice, CSP, CSS y JS |
| `internal/markdown/source.go`, `export.go` | raíz, lectura limitada a la raíz, imágenes y escritura |
| `internal/markdown/mermaid.go`, `callout.go`, `highlight.go`, `comments.go`, `rawhtml.go`, `links.go` | un tipo de contenido cada uno |
| `internal/markdown/find.go`, `recent.go` | recorrer carpetas, carpetas recientes |
| `internal/markdown/preview/server.go`, `watch.go` | rutas y seguridad; vigilancia y SSE |
| `internal/tui/markdownui/` | `model.go`, `finder.go`, `folders.go`, `view.go`, `msgs.go` |
| `internal/cli/markdown.go`, `markdown_html.go`, `markdown_view.go`, `markdown_panel.go` | comandos y apertura de la pantalla |

---

### Task 1: Conversión básica y página

**Files:**
- Create: `internal/markdown/convert.go`, `ids.go`, `codeblock.go`, `page.go`, `assets/style.css`, `assets/page.js`
- Test: `internal/markdown/convert_test.go`, `page_test.go`, `testdata/*.md` y `*.golden`

**Interfaces — Produces:**

```go
type Warning struct { // JSON: type, message, line
	Type, Message string
	Line          int // 0 if unknown
}
type Meta struct{ Title, Author, Date, Lang string } // from the front matter
type Heading struct{ Level int; ID, Text string }
type Document struct {
	Body       string
	Meta       Meta      // Title falls back to the first h1, then to Options.Name
	Headings   []Heading // levels 2 and 3
	Warnings   []Warning
	Diagrams   int
}
// Ref is what a resolver answers. An empty URL drops the link or image and keeps its text.
type Ref struct{ URL string; Warning *Warning }
type Options struct {
	Name  string                 // file name, for the title
	Image func(ref string) Ref   // nil keeps the reference as it is
	Link  func(ref string) Ref   // called only for local references, never for "#x" or "https:"
	Wiki  func(name string) (path string, ok bool) // note or image name → path from the root
}
func Convert(src []byte, o Options) (Document, error)

type PageOptions struct {
	Delivery            bool
	Title, Author, Date string // override the document's
	Today               time.Time
}
func RenderPage(d Document, o PageOptions) ([]byte, error)
```

- [ ] **Step 1: Pruebas que fallan.**
  - `TestConvert_Golden`: un caso por fila básica de la tabla del spec (tabla, tareas, tachado, enlace automático, nota al pie, código con lenguaje, código de lenguaje desconocido).
  - `TestConvert_HeadingIDs`: `## Instalación` → `instalación`; dos `## Notas` → `notas` y `notas-1`; `## ¿Qué es C++?` → `qué-es-c`.
  - `TestConvert_WindowsFile`: con BOM y CRLF, `Meta.Author` sale del frontmatter y `Meta.Title` del primer `#`.
  - `TestConvert_NotUTF8`: `[]byte{0xff, 0xfe, 'a'}` da un error que contiene `UTF-8` y `Options.Name`.
  - `TestConvert_Meta`: acepta `autor`/`author` y `fecha`/`date`, también como fecha YAML sin comillas; un frontmatter inválido no falla: da el aviso `frontmatter` y el resto se convierte.
  - `TestRenderPage`: contiene `<meta name="generator" content="devutils">`, `lang="es"` y la CSP; sin `Delivery` no hay encabezado aunque haya autor; con `Delivery` salen título, autor y fecha, y con `Today` en 2026-12-22 y sin fecha sale `22 de diciembre de 2026`; si el título coincide con el primer `#`, aparece una sola vez en el cuerpo; el índice sale con 3 títulos y no con 2.
  - `TestRenderPage_CSP`: el hash de cada `<script>` de la página está en `script-src`, y no aparece `unsafe-inline` ni `unsafe-eval` en `script-src`.
- [ ] **Step 2:** `go test ./internal/markdown`. Esperado: FAIL, falta el paquete.
- [ ] **Step 3: Implementar.** goldmark con GFM, Footnote, frontmatter, HTML crudo permitido e IDs propios (`parser.WithIDs`: minúsculas, letras y números Unicode, `-` y `_`; espacios a `-`). El código usa chroma con clases y un tema claro y otro oscuro. CSP: `default-src 'none'; base-uri 'none'; form-action 'none'; img-src data: https: http:; style-src 'unsafe-inline'; font-src data:; script-src <hashes>`. `page.js` pone el botón de copiar. CSS provisional, sobrio y legible, con impresión siempre clara; se cierra en la tarea 3.
- [ ] **Step 4:** `go test ./internal/markdown`. Esperado: PASS.
- [ ] **Step 5:** Commit `feat: convert Markdown to a self-contained page`.

### Task 2: Exportar con `markdown html`

**Files:**
- Create: `internal/markdown/source.go`, `export.go`, `internal/cli/markdown.go`, `internal/cli/markdown_html.go`
- Modify: `internal/cli/root.go` (`Deps`, comando), `internal/cli/shortcuts.go` (`asShortcut` recibe el grupo), `internal/config/config.go` (`Markdown.Author`, `DEVUTILS_MARKDOWN_AUTHOR`), `cmd/devutils/main.go`, `internal/cli/docker_test_helpers_test.go`
- Test: `source_test.go`, `export_test.go`, `internal/cli/markdown_test.go`, `shortcuts_test.go`, `config_test.go`

**Interfaces:**
- Consumes: `Convert`, `RenderPage`, `Options`, `Ref`, `Warning`.
- Produces:

```go
// Source is a document and the folder its references may not leave.
type Source struct{ Root, Path string } // absolute root; slash path from it
func OpenSource(file, root string) (Source, error) // root "" → FindRoot
func FindRoot(file string) string                  // nearest .obsidian or .git, else its folder
func (s Source) ReadFile(rel string) ([]byte, error) // through os.Root
func (s Source) Image(ref string) (data []byte, mime string, w *Warning)

func Export(s Source, p PageOptions) ([]byte, []Warning, error)
func DefaultOutput(file string) string        // same name, .html
func IsOurs(path string) (bool, error)        // has the generator meta
func WriteFile(path string, data []byte) error // temp file and rename

// cli.Deps
OpenBrowser       func(target string) error
MarkdownStatePath string
```

- [ ] **Step 1: Pruebas que fallan, dominio.**
  - `TestFindRoot`: `.obsidian` dentro de un repo gana por cercanía; sin ninguno, la carpeta del archivo. `OpenSource` con un `root` que no contiene el archivo falla.
  - `TestSource_Image`: PNG da `image/png`; SVG da `image/svg+xml`; `mi%20foto.png` y `mi foto.png` encuentran el mismo archivo; un `.png` con texto da el aviso `image_invalid`; uno que no existe, `image_missing`; `../fuera.png`, una ruta absoluta y un enlace simbólico hacia fuera, `image_outside` con `--root` en el mensaje.
  - `TestExport`: la imagen sale como `data:image/png;base64,`; una imagen `https:` se conserva con el aviso `image_remote`; un enlace a `otro.md` queda como texto con el aviso `link_local`; `#sección` y `https:` se conservan sin aviso.
- [ ] **Step 2: Pruebas que fallan, comando.** Cada una con `newHarness` y archivos en `t.TempDir()`.
  - `md` y `mhtml` equivalen a `markdown html`; la prueba de atajos cubre también los de Markdown.
  - Sin archivo y sin terminal: código 2. Con dos archivos y `-o`: código 2. `--json -o -`: código 2.
  - Reexportar reemplaza un `.html` propio sin preguntar; uno ajeno sin terminal da código 2 y queda intacto; con `--yes` se reemplaza.
  - Dos archivos, uno con destino ajeno y sin terminal: no se escribe ninguno, código 2. Dos archivos, uno inexistente: se escribe el otro, código 1.
  - `--json`: golden con `input`, `output`, `bytes`, `warnings` (`[]`) y `error` (`""`).
  - `--entrega` usa `markdown.author`; `--author` le gana; sin autor hay aviso y código 0. `--author X` sin `--entrega` también pone el encabezado.
  - `--open` llama a `OpenBrowser`; si falla, muestra la ruta y el código es 0.
- [ ] **Step 3:** `go test ./internal/markdown ./internal/cli ./internal/config`. Esperado: FAIL.
- [ ] **Step 4: Implementar.** El tipo de imagen se decide por contenido: `http.DetectContentType`, más AVIF (`ftypavif`) y SVG (primer elemento `<svg`). `OpenBrowser` real: `xdg-open` en Linux y `rundll32 url.dll,FileProtocolHandler` en Windows, sin esperar a que termine. El autocompletado usa `cobra.ShellCompDirectiveFilterFileExt` con `md` y `markdown`. Mientras no exista la pantalla (tarea 7), `html` sin archivo es error de uso también con terminal.
- [ ] **Step 5:** `make test && make lint`. Esperado: PASS.
- [ ] **Step 6:** Commit `feat: markdown html (mhtml) exports a document as one file`.

### Task 3: Estilo de la página

**Files:**
- Modify: `internal/markdown/assets/style.css`, `page.go` (si el estilo elegido lleva fuentes)

- [ ] **Step 1:** Escribir en el scratchpad dos documentos de muestra inventados, uno técnico (tablas anchas, código, listas, citas, índice) y una entrega, y exportarlos con dos variantes tipográficas distintas de verdad, no dos ajustes de la misma.
- [ ] **Step 2: Parar y pedir a bmunoz que abra las cuatro páginas y elija.** Revisa tema claro, oscuro, ventana estrecha y vista de impresión. Las tareas 4 a 6 no dependen de la respuesta y pueden avanzar mientras.
- [ ] **Step 3:** Aplicar la elegida. Fuentes incrustadas solo con licencia libre y hasta 150 KB en total, con su licencia en `assets/`.
- [ ] **Step 4:** `go test ./internal/markdown`. Esperado: PASS. Commit `feat: final style of the Markdown page`.

### Task 4: Contenido especial

**Files:**
- Create: `internal/markdown/mermaid.go`, `callout.go`, `highlight.go`, `comments.go`, `rawhtml.go`, `links.go`, `assets/mermaid.min.js.gz`, `assets/mermaid.LICENSE`, `assets/diagrams.js`
- Test: un `_test.go` por archivo

**Interfaces — Produces:** `func NewWikiIndex(s Source) func(name string) (path string, ok bool)`, para `Options.Wiki`. `Convert` y `RenderPage` no cambian de firma.

- [ ] **Step 1: Mermaid primero.** `TestMermaid`: un bloque `mermaid` aumenta `Diagrams`, y la página lleva la librería solo si `Diagrams > 0`, con su hash en la CSP. Implementar con `securityLevel: 'strict'` y el tema neutro sobre fondo claro, para que se vea igual en oscuro e impreso. Si un diagrama falla, `diagrams.js` deja su código y el texto «No se pudo dibujar este diagrama».
- [ ] **Step 2: Comprobar Mermaid en el navegador.** Exportar al scratchpad una página con un diagrama de flujo, uno de secuencia, uno entidad-relación y uno con error, además de un `<script>`, un `onerror=` y un enlace `javascript:`. bmunoz la abre en Firefox sin red: se ven tres diagramas y un mensaje, y nada ajeno se ejecuta. Si la CSP lo impide, relajarla solo en páginas con diagramas; si no basta, consultar a bmunoz.
- [ ] **Step 3: Pruebas que fallan, resto.**
  - `TestCallouts`: `> [!WARNING] Título` usa ese título; sin título, «Advertencia»; `[!tip]-` da `<details>` cerrado y `+` abierto; `[!inventado]` se ve como nota; una cita normal no cambia.
  - `TestHighlight`: `==hola==` da `<mark>hola</mark>`; `a == b` y el código no cambian.
  - `TestComments`: `<!-- x -->` en línea, en bloque y de varias líneas, y `%%x%%` en línea y en bloque, no dejan rastro en `Body`; dentro de código se conservan; `100%% seguro` no cambia.
  - `TestRawHTML`: `<details>`, `<br>` y `<kbd>` se conservan; `<img src="img/x.png">` pasa por `Options.Image` y `<a href="otro.md">` por `Options.Link`; `script`, `style`, `iframe`, `object`, `embed`, `form`, `meta`, `base` y `link` se eliminan, y también los atributos `on*`.
  - `TestWikilinks`: `[[nota]]`, `[[nota|texto]]`, `[[nota#Título]]` y `![[mi foto.png]]` se resuelven por nombre dentro de la raíz, sin distinguir mayúsculas; con dos candidatos gana el de ruta más corta; sin candidato, texto y aviso `link_missing`; `![[nota]]`, texto y aviso `embed_note`.
  - `TestMathWarning`: un bloque `$$` da un aviso `math` y se ve como está escrito; `$total` y `$5 y $10`, ninguno.
- [ ] **Step 4:** `go test ./internal/markdown`. Esperado: FAIL en lo nuevo.
- [ ] **Step 5: Implementar.** Comentarios y resaltado son parsers de goldmark, no reemplazos sobre el texto, para respetar el código. `rawhtml.go` recorre cada fragmento con el tokenizador de `x/net/html`, sin exigir que esté completo: un `<details>` suele abrirse y cerrarse en bloques distintos. El índice de wikilinks se crea la primera vez que hace falta y salta las mismas carpetas que el buscador (`skipDir`, en `links.go`, que la tarea 6 reutiliza). Al exportar con diagramas, `html` sugiere `markdown view` por stderr.
- [ ] **Step 6:** `make test && make lint`. Esperado: PASS. Commit `feat: diagrams, callouts, wikilinks and safe raw HTML in Markdown`.

### Task 5: Vista en vivo

**Files:**
- Create: `internal/markdown/preview/server.go`, `watch.go`, `internal/markdown/assets/live.js`, `internal/cli/markdown_view.go`
- Modify: `internal/markdown/page.go` (`PageOptions.Live`), `internal/cli/shortcuts.go`
- Test: `preview/server_test.go`, `watch_test.go`, `internal/cli/markdown_view_test.go`

**Interfaces — Produces:**

```go
// PageOptions gains: Live *Live // nil when exporting
type Live struct{ EventsURL string }

type Config struct{ Poll time.Duration } // zero means 300 ms
func New(c Config) (*Server, error)      // listens on 127.0.0.1:0
func (s *Server) Open(src markdown.Source, p markdown.PageOptions) (url string)
func (s *Server) Close() error
```

- [ ] **Step 1: Pruebas que fallan, servidor.** Con `net/http` real contra `Open`:
  - 200 en el documento y en un `.md` enlazado; la imagen llega con su tipo; `mi nota.md` y `año.md` funcionan.
  - 404 con clave incorrecta, `..` codificado, enlace simbólico hacia fuera, `.env`, `.git/config` y un `.png` que contiene texto. 403 con `Host: evil.test`. 405 con POST.
  - La CSP de la vista añade solo `connect-src 'self'`. Los avisos salen en la franja, que no existe en `Export`.
  - Un archivo que no es UTF-8 da una página con el error, y la recarga sigue activa.
- [ ] **Step 2: Pruebas que fallan, cambios.** Con `Poll` de 5 ms: guardar el documento, reemplazarlo con `os.Rename` y cambiar una imagen suya emiten `change`; borrarlo emite `gone` y recrearlo, `change`; cerrar la conexión detiene su vigilancia; `Close` termina en menos de un segundo con una conexión SSE abierta.
- [ ] **Step 3: Pruebas que fallan, comando.** `mview` equivale a `markdown view`; muestra la dirección por stdout; `--no-open` no llama a `OpenBrowser`; si este falla, avisa y sigue; al cancelar el contexto termina sin error (código 0); `--json` y la falta de archivo dan código 2.
- [ ] **Step 4:** `go test ./internal/markdown/... ./internal/cli`. Esperado: FAIL.
- [ ] **Step 5: Implementar.** Rutas `/<clave>/<n>/<ruta>`, donde `n` identifica la raíz abierta; `?part=1` devuelve en JSON `title`, `toc`, `body` y `warnings`, y `?events=1` es el SSE. La clave son 16 bytes de `crypto/rand` en hexadecimal. `live.js` sustituye el cuerpo y el índice, vuelve a dibujar los diagramas y los botones, mantiene el desplazamiento y muestra la franja «El archivo ya no existe» o «devutils se cerró».
- [ ] **Step 6:** `go test -race ./internal/markdown/... ./internal/cli && make lint`. Esperado: PASS. Commit `feat: markdown view (mview) shows a document and follows its changes`.

### Task 6: Buscar documentos y recordar carpetas

**Files:**
- Create: `internal/markdown/find.go`, `recent.go`
- Test: `find_test.go`, `recent_test.go`

**Interfaces — Produces:**

```go
type File struct{ Path string; ModTime time.Time; Size int64 } // Path relative to dir
// Find sends the documents under dir in batches and returns when done or ctx is cancelled.
func Find(ctx context.Context, dir string, batch func([]File)) error
func SortRecent(fs []File)

type Recent struct{ Path string }
func (r Recent) Load() []string        // damaged or missing file: empty
func (r Recent) Add(dir string) error  // first, no duplicates, at most ten
func StartDir(cwd, home string, recent []string) string
```

- [ ] **Step 1: Pruebas que fallan.** `TestFind`: encuentra `.md`, `.MD` y `.markdown`; salta carpetas ocultas, `node_modules`, `vendor`, `dist`, `build`, `target`, `__pycache__` y enlaces simbólicos a carpetas; una carpeta sin permiso no detiene la búsqueda; al cancelar termina. `TestRecent`: once carpetas dejan diez; repetir una la sube; un JSON dañado da lista vacía. `TestStartDir`: en el home usa la última que todavía exista; en otra carpeta, la actual.
- [ ] **Step 2:** `go test ./internal/markdown -run 'Find|Recent|StartDir'`. Esperado: FAIL.
- [ ] **Step 3: Implementar** con `filepath.WalkDir`, enviando un lote cada 200 archivos o 100 ms, lo que ocurra primero.
- [ ] **Step 4:** El mismo comando. Esperado: PASS. Commit `feat: find Markdown documents and remember folders`.

### Task 7: Pantalla interactiva y menú

**Files:**
- Create: `internal/tui/markdownui/model.go`, `finder.go`, `folders.go`, `view.go`, `msgs.go`, `internal/cli/markdown_panel.go`
- Modify: `internal/cli/menu.go`, `markdown.go`, `markdown_html.go`, `markdown_view.go`
- Test: `internal/tui/markdownui/model_test.go`, `internal/cli/menu_test.go`, `markdown_test.go`

**Interfaces:**
- Consumes: `Find`, `SortRecent`, `Recent`, `preview.Server`, `components.HelpBar`, `components.Confirm`, `tui.Theme`.
- Produces:

```go
type Deps struct {
	Dir      string
	Recent   []string
	Find     func(ctx context.Context, dir string, batch func([]markdown.File)) error
	View     func(file string) (url string, err error)
	Export   func(file string, delivery, overwrite bool) (ExportResult, error)
	Remember func(dir string)
	Theme    tui.Theme
	FromMenu bool
	PickOnly bool // `html` and `view` without a file: enter chooses and ends
}
type ExportResult struct {
	Output       string
	Warnings     []markdown.Warning
	NeedsConfirm bool // the target exists and is not ours; nothing was written
}
func New(d Deps) *Model
func (m *Model) BackToMenu() bool
func (m *Model) Picked() string
func (m *Model) Close()
```

- [ ] **Step 1: Pruebas que fallan.**
  - Escribir filtra y muestra `3 de 85`; un lote nuevo respeta el filtro y el archivo resaltado; un lote de una carpeta anterior (`gen` viejo) se ignora.
  - `enter` llama a `View` y muestra la dirección; `ctrl+e` y `ctrl+d` llaman a `Export` con `delivery` falso y verdadero; `NeedsConfirm` abre la confirmación, y aceptarla repite con `overwrite`.
  - `esc` borra primero el filtro y después vuelve al menú; sin menú, sale. La letra `q` se escribe en el filtro. `ctrl+c` sale.
  - `ctrl+o` muestra recientes, `..` y subcarpetas; `enter` entra, `ctrl+s` busca allí y llama a `Remember`, `esc` no cambia nada.
  - Un clic selecciona y la rueda desplaza. Con `PickOnly`, `enter` deja el archivo en `Picked` y termina, y la ayuda solo ofrece elegir, carpeta y salir.
  - Para anchos de 20 a 160 y altos de 6 a 50, ninguna línea excede el ancho ni hay más líneas que el alto, también con nombres largos y tildes.
  - Menú: `markdown` está activo con los atajos `mhtml` y `mview`, y `esc` vuelve con esa entrada resaltada. `devutils markdown` sin terminal muestra la ayuda.
- [ ] **Step 2:** `go test ./internal/tui/markdownui ./internal/cli`. Esperado: FAIL.
- [ ] **Step 3: Implementar.** Búsqueda, vista y exportación van en `tea.Cmd` y vuelven como mensajes; `Close` cancela la búsqueda. El servidor se crea la primera vez que se pulsa `enter` y se cierra al salir. `html` y `view` sin archivo abren la pantalla con `PickOnly` si hay terminal.
- [ ] **Step 4:** `make test && make lint && make build`. Esperado: PASS.
- [ ] **Step 5:** Commit `feat: Markdown screen with a finder, in the root menu`.

### Task 8: Documentación y comprobación final

**Files:**
- Modify: `README.md`, `CLAUDE.md`

- [ ] **Step 1: README.** Introducción, tabla de comandos, una sección por comando, atajos `m`, teclas de la pantalla, `markdown.author` en Configuración, y qué se convierte y qué no (fórmulas, `![[nota]]`, diagramas con error).
- [ ] **Step 2: CLAUDE.md.** Las capas nuevas, la regla de que la vista y la exportación comparten `Convert`, la CSP por hash y la letra `m`.
- [ ] **Step 3: Comprobar todo a la vez:** `make test`, `make lint`, `make build` y `make build-windows` en paralelo. Esperado: todo pasa.
- [ ] **Step 4: Documentos reales.** Exportar los `.md` propios de bmunoz a una carpeta del scratchpad, en varios procesos y en cerca de un minuto. Esperado: ningún fallo salvo archivos que no sean UTF-8; revisar una muestra de avisos por tipo. Ningún archivo se escribe junto a los originales.
- [ ] **Step 5: Rapidez.** Un documento normal se exporta en menos de 0,5 s y `Find` entrega el primer lote de `~/personal` en menos de 1 s, medido tres veces.
- [ ] **Step 6: Con bmunoz.** Recorrer los puntos 2 a 5 y 8 de la verificación del spec, en Firefox y en Windows Terminal.
- [ ] **Step 7:** Commit `docs: Markdown utility in the README and CLAUDE.md`.
