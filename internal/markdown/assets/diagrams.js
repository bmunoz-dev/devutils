"use strict";

// Mermaid 11.17.2, (c) Knut Sveidqvist, MIT License: https://mermaid.js.org
mermaid.initialize({
  startOnLoad: false,
  securityLevel: "strict",
  suppressErrorRendering: true,
  // One theme on a white background: it reads the same in the dark theme and
  // on paper, and the drawing need not be redone when the theme changes.
  theme: "neutral",
});

let diagramCount = 0;

// Draws the diagrams under root. One with errors keeps its source, with a
// note on top. Returns how many failed.
async function drawDiagrams(root) {
  let failed = 0;
  for (const figure of root.querySelectorAll(".diagram")) {
    const source = figure.querySelector("pre");
    if (!source) continue;
    try {
      // Mermaid removes whatever has this ID. With a capital letter it cannot
      // be a heading, whose IDs have none.
      const { svg } = await mermaid.render("Diagram-" + diagramCount++, source.textContent);
      const drawing = document.createElement("div");
      drawing.className = "drawing";
      drawing.innerHTML = svg;
      source.replaceWith(drawing);
    } catch (err) {
      failed++;
      console.warn(err);
      const note = document.createElement("p");
      note.className = "diagram-error";
      note.textContent = "No se pudo dibujar este diagrama";
      figure.prepend(note);
    }
  }
  return failed;
}

// live.js waits for it to add the failures to the warnings.
let diagramsReady = drawDiagrams(document);
