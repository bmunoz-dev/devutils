# Panel de Docker en blanco y negro con gráficas de stats

Fecha: 2026-12-22. Estado: aprobado por bmunoz.

## Intención

El menú raíz ya es en blanco y negro; el panel de Docker debe verse igual. El panel derecho muestra el rendimiento del contenedor seleccionado con gráficas alimentadas por los stats en vivo. Referencia visual: https://co.pinterest.com/pin/1009017491534891961/ (un catálogo de tipos de gráfica; se toma el estilo, no el morado).

## Qué cambia

- **Tema.** `internal/tui/theme.go` deja de usar cian, verde, ámbar y rojo. Quedan el color de texto de la terminal, negrita, video inverso para la selección y grises para lo secundario. Afecta a todo Docker: pestañas, formularios, confirmaciones y registros. Los errores van en negrita y siempre con texto; el estado del contenedor se distingue por la forma (● / ○) y la palabra.
- **CPU: área rellena**, dibujada en braille, con los números de la escala a la izquierda y el tiempo debajo. La escala se ajusta al consumo reciente, para que un contenedor al 2 % no se vea plano.
- **Memoria: anillo** con el porcentaje del límite en el centro y `usado / límite` debajo.
- **Red y disco: dos líneas** por gráfica, continua para entrada/lectura y punteada para salida/escritura, con las cifras actuales en el título.
- **Puertos e imagen** siguen al final del panel.

## Tamaños

- Amplio: CPU y anillo lado a lado; red y disco con gráfica.
- 80×24: CPU en área, memoria en barra, red y disco solo en cifras.
- 60 columnas: una línea por métrica, con sparkline para CPU y barra para memoria.
- Si falta alto, se quitan primero las gráficas de red y disco; puertos e imagen deben seguir visibles.

## Estados

- Contenedor detenido: «Sin métricas: el contenedor no está en ejecución.»
- Sin muestras todavía: «esperando datos…».
- Métrica inexistente: `n/d`, sin gráfica. Las tasas necesitan dos muestras y muestran `…` hasta entonces.
- Memoria sin límite conocido (0): solo la cifra usada, sin anillo ni barra.

## Enfoques considerados

1. **Una gráfica según el dato (elegido).** Área, anillo y líneas: cada forma responde a la pregunta de su métrica.
2. **Todo con barras horizontales.** Más simple y compacto, pero pierde el historial.
3. **Todo con líneas.** Uniforme, pero no deja ver cuánta memoria queda.

Radar, dispersión y torta se descartan porque no hay categorías que comparar.

## Fuera de alcance

El comando `docker stats` y su `--json`, la obtención de datos del motor, el menú raíz y añadir temas elegibles.

## A criterio de quien lo construya

Los umbrales exactos de ancho y alto, los pasos de la escala y dónde vive el lienzo braille compartido (`internal/tui/canvas.go` hoy es privado de `tui`). El README se actualiza si describe el aspecto del panel.
