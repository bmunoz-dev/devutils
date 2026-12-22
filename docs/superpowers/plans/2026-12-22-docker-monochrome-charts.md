# Docker en blanco y negro con gráficas: plan de implementación

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Que todo el panel de Docker use el blanco y negro del menú y que el detalle de un contenedor muestre sus stats en vivo con área, anillo y líneas.

**Architecture:** El lienzo braille del menú sale a un paquete propio que comparten el menú y las gráficas. Las gráficas son funciones puras en `components` que devuelven líneas de texto sin estilo. `dockerui/metrics.go` elige la distribución según el espacio y aplica el tema.

**Tech Stack:** Go, Bubble Tea v2, Lip Gloss v2; sin dependencias nuevas.

**Spec:** `docs/superpowers/specs/2026-12-22-docker-monochrome-charts-design.md`

## Global Constraints

- Nombres y comentarios en inglés, explicando el porqué; textos visibles en español.
- Compila para Linux y Windows sin cgo.
- Solo color de la terminal, negrita, video inverso y grises 240 y 245. Nada se distingue solo por el gris.
- El menú raíz, `docker stats` y su `--json` no cambian.
- Todo el estado se toca desde `Update`; dibujar no pide datos.
- Trabajo en la rama `feat/docker-monochrome-charts`, un commit por tarea. `.claude/` y `skills-lock.json` no se incluyen.

## Review Focus

- CPU por encima de 100 % (varios núcleos): la escala crece y el área no se sale. Prueba en la tarea 2.
- `MemLimit` igual a 0: solo la cifra usada, sin división por cero ni barra. Prueba en la tarea 3.
- Primera muestra: sin tasas inventadas, muestra `…`. Prueba en la tarea 3.
- Terminal muy pequeña o cambio de tamaño: ninguna línea excede el ancho ni el alto, y puertos e imagen siguen visibles. Prueba en la tarea 3.
- Contador que retrocede al reiniciar el contenedor: la tasa es 0, sin pico. Prueba en la tarea 3.

---

### Task 1: Tema en blanco y negro

**Files:**
- Modify: `internal/tui/theme.go`, `internal/tui/dockerui/wizards.go` (`huhTheme`, solo si conserva color)
- Test: `internal/tui/theme_test.go` (nuevo), `internal/tui/dockerui/wizards_test.go`

**Interfaces:**
- Produces: los mismos campos de `tui.Theme` y `NewTheme(name string, color bool) Theme`.

- [ ] **Step 1: Pruebas que fallan.** `TestTheme_Monochrome` recorre todos los estilos de `NewTheme("default", true)` y comprueba que el color de texto es `lipgloss.NoColor{}`, `Color("240")` o `Color("245")`, y que ninguno tiene fondo. También comprueba `Selected.GetReverse()`, `Danger.GetBold()` y `Accent.GetBold()`. `TestHuhTheme_Monochrome` comprueba lo mismo en los estilos de `Focused` y `Blurred` de `huhTheme`.
- [ ] **Step 2:** `go test ./internal/tui/... -run Monochrome -v`. Esperado: FAIL por los colores 45, 42, 214 y 203.
- [ ] **Step 3: Cambiar la paleta.** `Accent`, `Warn`, `Danger` y `Title` en negrita; `OK` sin estilo; `Selected` en negrita e inverso, igual que `Mark`; `Muted`, `Status` y `Dim` en 245 (`Dim` también tenue); `Border` y `Art` en 240. Actualizar el comentario de la paleta.
- [ ] **Step 4:** `go test ./internal/...`. Esperado: PASS.
- [ ] **Step 5:** Commit `feat: black and white theme for the Docker panel`.

### Task 2: Lienzo compartido y gráficas

**Files:**
- Create: `internal/tui/braille/canvas.go`, `internal/tui/components/charts.go`
- Modify: `internal/tui/canvas.go` (`dots` usa `braille.Canvas` y conserva solo las tintas)
- Test: `internal/tui/braille/canvas_test.go`, `internal/tui/components/charts_test.go`

**Interfaces:**
- Produces, en `braille` (coordenadas en puntos, 2×4 por celda; fuera del lienzo se ignora):
  - `func New(w, h int) *Canvas`
  - `func (c *Canvas) Set(x, y int) (cell int, ok bool)` y `func (c *Canvas) Unset(x, y int)`
  - `func (c *Canvas) Rune(cell int) rune`: 0 si la celda está vacía
  - `func (c *Canvas) Rows() []string`: h líneas de w celdas, con espacios en las vacías
- Produces, en `components` (texto sin estilo, exactamente `height` líneas de `width` celdas; `nil` si una medida es menor que 1):
  - `func Area(values []float64, window, width, height int, top float64) []string`
  - `func Lines(solid, dotted []float64, window, width, height int, top float64) []string`
  - `func Ring(fraction float64, width, height int, center string) []string`
  - `func Bar(fraction float64, width int) string`
  - `func NiceTop(v, floor float64) float64`

- [ ] **Step 1: Pruebas que fallan.**
  - `TestCanvas`: `New(1,1)` con `Set(0,0)` da `"⠁"`; con `Set(1,3)`, `"⢀"`; fuera de rango devuelve `ok == false`; tras `Unset` la celda da 0.
  - `TestNiceTop`: con mínimo 5, `0→5`, `2→5`, `12.3→20`, `42.5→50`, `100→100`, `340→500`.
  - `TestBar`: `Bar(0.5, 10) == "█████░░░░░"`; -1 da todo vacío; 2 y 1 dan todo lleno; `NaN` da todo vacío.
  - `TestArea`: todos los valores en `top` y la ventana completa llenan cada celda con `⣿`; un valor de 340 con `top` 100 no excede las medidas; con 2 valores de una ventana de 60, la mitad izquierda queda vacía.
  - `TestRing`: `Ring(0.41, 14, 7, "41%")` contiene `41%`; con fracción 1 hay más puntos que con 0; no falla con `NaN`.
  - `TestLines`: con la misma serie, la continua pinta más puntos que la punteada.
- [ ] **Step 2:** `go test ./internal/tui/... -run 'Canvas|NiceTop|Bar|Area|Ring|Lines'`. Esperado: FAIL, faltan las funciones.
- [ ] **Step 3: Implementar.** La muestra más nueva va a la derecha y `window` muestras ocupan todo el ancho, interpolando entre ellas. `NiceTop` sube por la escala 1-2-5 y nunca baja de `floor`. En `Ring`, la parte usada es un trazo grueso desde arriba en sentido horario y el resto una línea fina; `center` se escribe en la fila central.
- [ ] **Step 4:** `go test ./internal/tui/...`. Esperado: PASS, incluidas las pruebas del menú sin cambios.
- [ ] **Step 5:** Commit `feat: braille charts shared by the menu and the panel`.

### Task 3: Distribución del detalle

**Files:**
- Create: `internal/tui/dockerui/metrics.go` (recibe `metricLines` desde `containers.go`)
- Modify: `internal/tui/dockerui/containers.go`, `README.md`, `CLAUDE.md` (línea del panel: dónde viven las gráficas)
- Test: `internal/tui/dockerui/metrics_test.go`, `internal/tui/dockerui/panel_test.go`

**Interfaces:**
- Consumes: las funciones de la tarea 2, `docker.RatesBetween`, `output.Percent/Bytes/Rate/NA`.
- Produces: `func (p *Panel) metricLines(samples []docker.StatsSample, width, height int) []string`, con `height = p.bodyHeight() - 5` (título, dos líneas en blanco, puertos e imagen).

| Distribución | Condición | Contenido |
|---|---|---|
| Amplia | ancho ≥ 60 y alto ≥ 17 | CPU en área junto al anillo de memoria; debajo, RED y DISCO con líneas de 3 filas |
| Amplia sin líneas | ancho ≥ 60 y alto 11-16 | CPU y anillo; RED y DISCO en cifras |
| Media | ancho 42-59 y alto ≥ 8 | CPU en área; MEM en barra; RED y DISCO en cifras |
| Compacta | cualquier otro caso | Una línea por métrica: sparkline, barra y cifras; barra y sparkline desaparecen si no caben |

- [ ] **Step 1: Pruebas que fallan.**
  - `TestMetricLines_Layouts`: con 60 muestras, `(70,20)` contiene `MEMORIA`, `-60s`, `ahora` y braille en RED; `(70,12)` tiene anillo pero no líneas de red; `(46,13)` tiene braille en CPU y `█` en la línea `MEM`; `(34,13)` da 4 líneas sin braille.
  - `TestMetricLines_Fits`: para anchos de 1 a 120 y altos de 4 a 40, ninguna línea excede el ancho y no hay más líneas que el alto.
  - `TestMetricLines_NoMemoryLimit`: con límite 0 aparece la cifra usada, sin `%`, `/`, `█` ni `░` en memoria.
  - `TestMetricLines_FirstSample`: RED y DISCO muestran `…` y no `0B/s`.
  - `TestMetricLines_CounterReset`: si el contador baja, RED muestra `0B/s`.
  - `TestMetricLines_NotAvailable`: CPU, memoria y disco no disponibles muestran `n/d`, sin gráfica, en las cuatro distribuciones.
  - `TestPanel_PortsAlwaysVisible`: a 80×24 y 60×24, la vista contiene `Puertos` e `Imagen`.
  - En `panel_test.go`, cambiar las etiquetas `NET` y `DISK` por `RED` y `DISCO`, y buscar la gráfica de CPU en braille en la vista en lugar del sparkline en su línea.
- [ ] **Step 2:** `go test ./internal/tui/dockerui -run 'MetricLines|PortsAlways'`. Esperado: FAIL.
- [ ] **Step 3: Implementar.** CPU usa `NiceTop(máximo, 5)` y muestra el tope, la mitad y 0 en el eje. Las líneas usan como tope el mayor de las dos series. RED muestra `↓` y `↑`; DISCO, `r` y `w`. En la distribución amplia, la leyenda del título dice qué trazo es cada serie (`━` y `┄`). Títulos en `Title`, ejes en `Muted` y gráficas con el color de la terminal.
- [ ] **Step 4: Documentar.** En el README, describir las gráficas en la pestaña Contenedores y cómo se reducen según el tamaño.
- [ ] **Step 5: Comprobar todo.** `make test && make lint && make build && make build-windows`. Esperado: todo pasa. Abrir después el panel real a 120×32, 80×24 y 60×24 y revisar pestañas, un formulario, una confirmación y los registros.
- [ ] **Step 6:** Commit `feat: live stats charts in the container detail`.
