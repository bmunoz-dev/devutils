# Diseño: Markdown → HTML en devutils

## Context

devutils reúne cinco utilidades y hoy solo existe la de Docker. Esta es la segunda del menú (`internal/cli/menu.go`), y el diseño del 2026-12-21 solo la nombraba. bmunoz quiere dos cosas: enviar un documento como un solo `.html` a desarrolladores, profesores o compañeros, y leer él mismo sus `.md` en el navegador mientras los edita. Tiene unos 1.080 `.md` propios: 505 con tablas, 325 con código, 237 con enlaces a otros `.md`, 60 con wikilinks, 25 con Mermaid, 17 con imágenes locales y 32 con comentarios HTML (conteos aproximados). No tiene Pandoc ni Chromium instalados; sí Firefox.

## Objetivos

- **Exportar**: un `.md` produce un `.html` único que se abre con doble clic y sin internet, con estilos e imágenes locales dentro.
- **Ver**: abre el `.md` en el navegador y lo actualiza al guardar, sin perder el punto de lectura.
- Las dos usan la misma conversión y los mismos estilos: lo que se ve es lo que se envía.
- Se usa desde el menú (con buscador) o directamente desde la terminal.

**Sería un fracaso aunque funcione** (los tres los marcó bmunoz): que se vea feo o genérico; que sea lento o tenga pasos de más; que algo del `.md` no se convierta y nadie avise.

**No objetivos**: convertir una carpeta en un sitio, generar solo el HTML del contenido, crear PDF (la página queda lista para «Imprimir → Guardar como PDF»), editar Markdown y compartir la vista en la red.

## Enfoques considerados

**Vista en vivo.** (1) **Servidor local dentro de devutils, elegido por bmunoz**: conserva el punto de lectura y abre enlaces a otros `.md`, a cambio de más código. (2) Archivo temporal que se recarga: más simple, pero parpadea y no convierte los enlaces. (3) Lanzar go-grip: rápido de hacer, pero es otra instalación y se vería distinto a lo exportado.

**Aspecto.** (1) **Un estilo que se adapta, elegido por bmunoz**. (2) Dos estilos a elegir: más control, pero otra decisión cada vez. (3) Copia de GitHub: poco formal para una entrega.

**Elegir archivo.** Buscador, explorador de carpetas o **ambos, elegido por bmunoz**.

**Conversión (decisión mía).** goldmark v1 en vez de Pandoc, que obligaría a instalarlo. La v2 de goldmark ya existe, pero las extensiones de abajo dependen de la v1.

## Comandos

```
devutils markdown [carpeta]          → pantalla interactiva; sin terminal muestra la ayuda
devutils markdown html <archivo...>  → exporta        (atajo mhtml)
    -o, --output <ruta>   otro destino, solo con un archivo; «-» escribe en stdout
    --open                abre el resultado en el navegador
devutils markdown view <archivo>     → vista en vivo  (atajo mview)
    --no-open             solo muestra la dirección

Comunes a html y view:
    --entrega             añade el encabezado con título, autor y fecha
    --author, --date, --title   cambian esos datos; --author y --date implican --entrega
    --root <carpeta>      raíz del documento, si la automática no sirve
```

- `md` es alias de `markdown`. Los atajos usan la letra `m` y su propio grupo en la ayuda, como `addDockerShortcuts` en `internal/cli/shortcuts.go`.
- `html` y `view` sin archivo abren el buscador si hay terminal; al elegir hacen lo suyo y terminan. Sin terminal es un error de uso (código 2).
- El autocompletado sugiere solo carpetas y archivos `.md`/`.markdown`.
- **Destino**: junto al `.md`, con el mismo nombre y extensión `.html`. Si ya existe y lo creó devutils (lleva `<meta name="generator" content="devutils">`), se reemplaza; si no, pide confirmación (`--yes` la salta; sin terminal y sin `--yes`, código 2). Se escribe en un temporal y se renombra, para no dejar archivos a medias.
- `html` muestra la ruta creada por stdout y los avisos por stderr. `--json` con `-o -` es un error de uso.
- **Contrato de `--json`**: una lista con un elemento por archivo, `{input, output, bytes, warnings, error}`. `warnings` es una lista de `{type, message, line}` (`[]` si no hay; `line` es 0 si no se conoce) y `error` es `""` si salió bien.
- **Varios archivos**: los destinos y las confirmaciones se revisan todos antes de escribir; si falta una confirmación y no hay terminal, no se escribe nada y termina con código 2. Después, si uno falla, sigue con los demás y termina con código 1.
- `view` ocupa la terminal hasta `ctrl+c`, que aquí es la forma normal de terminar: código 0. `--json` no aplica y da error de uso.

## Pantalla interactiva

```
┌ devutils · markdown ─────────────────── ~/personal/andERP ─┐
│ > sdd arq_                                    3 de 85      │
│ ▶ docs/sdd/02-arquitectura.md        hace 2 h      14 KB   │
│   docs/sdd/07-arquitectura-datos.md  ayer          22 KB   │
├────────────────────────────────────────────────────────────┤
│ ● viendo 02-arquitectura.md · http://127.0.0.1:41873/…     │
│ enter ver · ctrl+e exportar · ctrl+d entrega               │
│ ctrl+o carpeta · esc volver                                │
└────────────────────────────────────────────────────────────┘
```

- **Buscador**: lista los `.md` de la carpeta y sus subcarpetas, los más recientes primero, y filtra al escribir. La lista aparece mientras se sigue recorriendo el disco. Se salta las carpetas ocultas, `node_modules`, `vendor`, `dist`, `build`, `target` y `__pycache__`, y no sigue enlaces simbólicos a carpetas.
- **Carpeta (`ctrl+o`)**: muestra primero las usadas hace poco y luego las subcarpetas de la actual, con `..` para subir. `enter` entra, `ctrl+s` busca en ella y `esc` vuelve sin cambiar.
- **Carpeta inicial**: la actual. Si es el `$HOME`, la última usada. Se recuerdan diez en `os.UserCacheDir()/devutils/markdown.json`; si el archivo está dañado, se ignora.
- **`enter`** abre el navegador y deja la pantalla activa, así se pueden ver varios documentos. **`ctrl+e`** exporta y **`ctrl+d`** exporta como entrega; las dos muestran la ruta y los avisos. Si hay que reemplazar un archivo ajeno, confirma ahí mismo.
- `esc` borra el filtro si hay texto; si no, vuelve al menú, o sale si se entró directamente. `ctrl+c` sale. No hay `q` porque es una letra del buscador. El ratón selecciona y la rueda desplaza. Al salir se cierra el servidor.

## La página

- **Un solo estilo**: columna de lectura cómoda, tema claro u oscuro según el sistema y siempre claro al imprimir. Las tablas anchas se desplazan dentro de su marco y no rompen la página.
- **Índice** con los títulos de nivel 2 y 3 cuando hay al menos tres: al lado si la pantalla es ancha y plegable arriba si es estrecha.
- **Código** resaltado, con el lenguaje y un botón de copiar.
- **Encabezado de entrega** con título, autor y fecha, solo al pedirlo con `--entrega` o `ctrl+d` (decisión de bmunoz: ninguno de sus `.md` trae esos datos). El autor sale de `--author`, de `author`/`autor` en el frontmatter o de `markdown.author` en la configuración (`DEVUTILS_MARKDOWN_AUTHOR`), en ese orden; la fecha, de `--date`, de `date`/`fecha` o del día de hoy. Sin autor, se exporta igual y un aviso explica cómo configurarlo. El frontmatter nunca se muestra tal cual. El título sale de `--title`, del frontmatter, del primer `#` o del nombre del archivo, en ese orden; si coincide con el primer `#`, no se repite.
- **Idioma**: `lang` del frontmatter o `es`.
- **Muestras antes de cerrar el estilo**: se le enseñan a bmunoz dos variantes tipográficas con un documento técnico y una entrega, y elige. Se permiten fuentes incrustadas con licencia libre si no pasan de unos 150 KB en total.

## Qué se convierte

| Contenido | Cómo |
|---|---|
| Tablas, tareas, tachado, enlaces automáticos, notas al pie | extensiones incluidas en goldmark |
| Frontmatter | `go.abhg.dev/goldmark/frontmatter` |
| Código | bloque propio sobre `chroma`; un lenguaje desconocido sale sin colores |
| Mermaid | lo dibuja el navegador con la librería incrustada (unos 3,5 MB, solo si hay diagramas); en el binario va comprimida, cerca de 1 MB |
| Avisos de GitHub y Obsidian (`> [!NOTE]`, plegables con `-`/`+`) | transformación propia; un tipo desconocido se ve como nota |
| `[[nota]]`, `[[nota\|texto]]`, `![[imagen.png]]` | `go.abhg.dev/goldmark/wikilink`, buscando por nombre dentro de la raíz |
| `==resaltado==` | extensión propia |
| Fórmulas | **fuera, por decisión de bmunoz**: se ven como están escritas; los bloques `$$` dan aviso y `$…$` no, porque suele ser dinero o variables |
| HTML dentro del `.md` (`<details>`, `<br>`…) | se conserva, pero sin poder ejecutar scripts |
| Comentarios `<!-- -->` y `%%…%%` | **se eliminan**: suelen ser notas internas que el destinatario no debe ver |

**Avisos**: imagen que no existe, que no es una imagen o que está fuera de la raíz (se sugiere `--root`); imagen de internet (se deja el enlace; el destinatario necesitará conexión); incrustar una nota entera con `![[nota]]` (queda como texto); bloques `$$`; y, solo al exportar, enlaces a archivos locales (quedan como texto, porque el destinatario no los tiene). Cada aviso dice qué fue y, si se puede, en qué línea. En la vista salen en una franja plegable de la página, que no va en lo exportado.

**Límite conocido**: un diagrama Mermaid con errores solo se detecta en el navegador. En su lugar se ve el código y un mensaje, y en la vista además cuenta como aviso; `html` no puede advertirlo sin Chromium. Por eso, al exportar con diagramas, sugiere revisarlos con `view`.

## Seguridad

- Cada página lleva una política de contenido (CSP) que solo permite los scripts de devutils, identificados por su hash. Así un `.md` ajeno no puede ejecutar nada, ni en la vista ni en lo exportado.
- Al exportar solo se incrusta un archivo si está dentro de la raíz, igual que en la vista, y su contenido es realmente una imagen (PNG, JPEG, GIF, WebP, AVIF, SVG). Un `.md` ajeno no puede colar otro archivo del equipo.
- El servidor escucha solo en `127.0.0.1`, en un puerto libre, con una clave aleatoria en la dirección, y rechaza peticiones con otro `Host`. Solo entrega Markdown convertido e imágenes de la raíz del documento, y usa `os.Root` para que ni `..` ni los enlaces simbólicos salgan de ella.
- **Raíz del documento**: la carpeta superior más cercana que tenga `.obsidian` o `.git`; si no hay, la carpeta del archivo. `--root` la cambia y debe contener el archivo. Es la misma desde la terminal, el buscador, la vista y la exportación.

## Arquitectura

```
internal/markdown/            dominio, sin terminal ni Cobra
  convert.go                  Convert(src, Options) (Document, error): HTML, título, índice, avisos
  codeblock.go callout.go highlight.go links.go comments.go    una pieza por tipo de contenido
  page.go                     plantilla, encabezado y CSP
  export.go                   incrusta imágenes, decide el destino y escribe el archivo
  find.go                     recorre carpetas buscando .md
  assets/                     style.css, page.js, live.js, mermaid.min.js.gz (con go:embed)
internal/markdown/preview/    servidor local: rutas, vigilancia de cambios y recarga
internal/tui/markdownui/      pantalla Bubble Tea
internal/cli/markdown*.go     comandos html y view, apertura de la pantalla
```

- `Convert` es una función pura sobre bytes. Recibe por `Options` cómo resolver imágenes y enlaces: al exportar, la imagen pasa a `data:`; en la vista, a una ruta del servidor. Las únicas diferencias entre las dos salidas son esa, los enlaces locales, la franja de avisos y `live.js`.
- **Recarga**: la página abre una conexión SSE; el servidor revisa cada 300 ms la fecha y el tamaño del documento abierto y sus imágenes, sin dependencias y sin problemas con los editores que reemplazan el archivo al guardar. Al cambiar, la página pide el contenido nuevo y sustituye solo el cuerpo y el índice. Si el archivo desaparece o devutils se cierra, lo indica con una franja y conserva lo último que se vio.
- **`cli.Deps`** recibe dos campos nuevos: `OpenBrowser func(url string) error` (`xdg-open` en Linux, `rundll32 url.dll,FileProtocolHandler` en Windows) y la ruta del archivo de carpetas recientes. Si el navegador no abre, se muestra la dirección y se sigue.
- Los comandos nuevos no usan `dockerEnv` ni tocan Docker.
- **Se reutiliza**: `output.Printer`, `confirm`, `isTTY` y `promptError` (`internal/cli/prompt.go`), `components.HelpBar` y `components.Confirm`, `tui.Theme`, `sahilm/fuzzy` como en `components/palette.go`, `menuLoop` y el patrón `FromMenu`/`BackToMenu` del panel de Docker. El trabajo lento va en `tea.Cmd` con campo `gen`, como en `dockerui/msgs.go`.
- **Menú**: la entrada `markdown` pasa a `Enabled: true` con los atajos `mhtml` y `mview`. Su nudo en la telaraña ya existe.

## Orden de trabajo

1. Conversión básica, página y `html`, con pruebas.
2. **Muestras de estilo para que bmunoz elija.** Lo demás no depende del resultado.
3. Contenido especial: Mermaid, avisos, wikilinks, resaltado y comentarios. Mermaid con CSP va primero, porque es lo menos seguro.
4. Servidor y `view`.
5. Pantalla interactiva y menú.
6. README (incluida `markdown.author` en Configuración), `CLAUDE.md` (arquitectura) y compilación para Windows.

Al aprobar: copiar este documento a `docs/superpowers/specs/2026-12-22-devutils-markdown-design.md`, confirmarlo en git sin coautor y sin mezclarlo con los archivos de `.claude/skills/` que ya están preparados, y escribir el plan detallado con la skill writing-plans.

## Queda a criterio de quien implemente

Versión de Mermaid y de chroma (la v3 si encaja), colores exactos, forma concreta de las rutas del servidor y textos de los mensajes. Si Mermaid no funciona con la CSP estricta, se relaja solo en las páginas con diagramas y sin permitir scripts del documento; si tampoco es posible, se consulta a bmunoz.

## Verificación

1. `make test`, `make lint` y `make build-windows` sin errores. Pruebas con golden por cada fila de la tabla, para cada aviso, y para el servidor: `..`, enlace simbólico hacia fuera, `Host` ajeno y clave incorrecta deben fallar.
2. Un `.md` con `<script>`, `onerror=` y un enlace `javascript:` no ejecuta nada en Firefox, ni exportado ni en la vista.
3. Exportar un documento con tablas, código, imagen y Mermaid; abrirlo sin red en Firefox y comprobar tema claro, oscuro y vista de impresión.
4. `dvu mview` sobre un documento largo: bajar hasta la mitad, guardar un cambio y ver que se actualiza en menos de un segundo sin moverse. Abrir desde ahí un enlace a otro `.md`.
5. Desde el menú: abrir Markdown, buscar, ver, exportar, exportar como entrega (con y sin `markdown.author`), cambiar de carpeta y volver con `esc`.
6. Convertir a una carpeta temporal todos los `.md` propios: ninguno debe fallar, y se revisan los avisos.
7. Rapidez: un documento normal se exporta en menos de medio segundo y el buscador muestra los primeros resultados de `~/personal` en menos de un segundo.
8. En Windows, bmunoz prueba `mhtml`, `mview` y el buscador en Windows Terminal.
