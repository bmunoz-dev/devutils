"use strict";

// Keeps the page up to date with the document. devutils says when it changed
// and the page asks for the new content, instead of loading everything
// again: that way the reader does not lose their place.
(() => {
  const status = document.getElementById("live-status");
  const warnings = document.getElementById("live-warnings");
  const main = document.querySelector("main");

  function say(text) {
    status.textContent = text;
    status.hidden = !text;
  }

  // The last heading above the top of the window, and how far it is. The
  // text around it is what is being read, even if what is above changes size.
  function place() {
    let mark = null;
    for (const h of main.querySelectorAll("h1[id], h2[id], h3[id], h4[id], h5[id], h6[id]")) {
      const top = h.getBoundingClientRect().top;
      if (top > 1 && mark) break;
      mark = { id: h.id, top };
      if (top > 1) break;
    }
    return { mark, y: scrollY };
  }

  function goTo({ mark, y }) {
    const h = mark && document.getElementById(mark.id);
    const top = h ? scrollY + h.getBoundingClientRect().top - mark.top : y;
    scrollTo({ top, behavior: "instant" });
  }

  // The diagrams that fail are only known here, once drawn.
  function addDiagramErrors(failed) {
    if (!failed) return;
    let list = warnings.querySelector("ul");
    if (!list) {
      warnings.innerHTML = "<details><summary></summary><ul></ul></details>";
      list = warnings.querySelector("ul");
    }
    const item = document.createElement("li");
    item.textContent = failed === 1 ? "Un diagrama tiene errores y se ve su código" : failed + " diagramas tienen errores y se ve su código";
    list.append(item);
    const total = list.children.length;
    warnings.querySelector("summary").textContent = total + (total === 1 ? " aviso" : " avisos");
  }

  async function update() {
    const response = await fetch("?part=1", { cache: "no-store" });
    if (!response.ok) return;
    const part = await response.json();
    // The first diagram needs Mermaid, which this page did not bring.
    if (part.diagrams > 0 && typeof drawDiagrams === "undefined") {
      location.reload();
      return;
    }
    const where = place();
    const unfolded = [...main.querySelectorAll("details")].map((d) => d.open);
    const warningsOpen = warnings.querySelector("details")?.open;

    // Without a fixed height the page would shrink for a moment and jump.
    main.style.minHeight = main.offsetHeight + "px";
    document.title = part.title;
    main.innerHTML = part.main;
    document.querySelector(".toc")?.remove();
    document.body.insertAdjacentHTML("afterbegin", part.contents);
    document.body.classList.toggle("has-toc", part.contents !== "");
    warnings.innerHTML = part.warnings;

    const folds = [...main.querySelectorAll("details")];
    if (folds.length === unfolded.length) folds.forEach((d, i) => { d.open = unfolded[i]; });
    addCopyButtons(main);
    placeContents();
    goTo(where);
    if (part.diagrams > 0) {
      addDiagramErrors(await drawDiagrams(main));
      goTo(where);
    }
    main.style.minHeight = "";
    if (warningsOpen && warnings.firstElementChild) warnings.firstElementChild.open = true;
    say("");
  }

  // One update at a time: two quick saves must not mix their contents.
  let queue = Promise.resolve();
  const events = new EventSource(document.body.dataset.events);
  events.addEventListener("change", () => {
    queue = queue.then(update).catch((err) => { console.warn(err); });
  });
  events.addEventListener("gone", () => say("El archivo ya no existe. Esto es lo último que se vio."));
  events.addEventListener("error", () => say("devutils se cerró: la página ya no se actualiza."));
  events.addEventListener("open", () => say(""));

  if (typeof diagramsReady !== "undefined") diagramsReady.then(addDiagramErrors);
})();
