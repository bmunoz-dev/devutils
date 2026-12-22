"use strict";

// Adds a copy button to every code block under root.
function addCopyButtons(root) {
  for (const block of root.querySelectorAll(".code")) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "copy";
    button.textContent = "Copiar";
    button.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(block.querySelector("code").textContent);
        button.textContent = "Copiado";
      } catch {
        button.textContent = "No se pudo copiar";
      }
      setTimeout(() => { button.textContent = "Copiar"; }, 1500);
    });
    block.append(button);
  }
}

// The table of contents is open beside the text on a wide screen, and folded
// above it on a narrow one.
function placeContents() {
  const toc = document.querySelector(".toc");
  if (toc) toc.open = matchMedia("(min-width: 72rem)").matches;
}

addCopyButtons(document);
placeContents();
matchMedia("(min-width: 72rem)").addEventListener("change", placeContents);
