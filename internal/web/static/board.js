(function () {
  "use strict";
  // Large forms open as dialogs on phones; desktop details and no-JS forms
  // remain intact. The same form continues to submit its CSRF and action.
  const mobile = window.matchMedia("(max-width: 760px)");
  const dialogs = [...document.querySelectorAll(".board-create, .board-column-menu, .board-add-card, .board-card-editor")];
  if (dialogs.length) {
    const scrim = document.createElement("button");
    scrim.type = "button";
    scrim.className = "board-modal-scrim";
    scrim.setAttribute("aria-label", "Закрыть диалог");
    scrim.tabIndex = -1;
    scrim.hidden = true;
    document.body.append(scrim);

    let active;
    function hideModal(restoreFocus) {
      if (!active) return;
      const dialog = active;
      active = undefined;
      delete dialog.dataset.boardDialog;
      const modal = dialog.querySelector(".board-form");
      modal.removeAttribute("role");
      modal.removeAttribute("aria-modal");
      modal.removeAttribute("aria-labelledby");
      document.body.classList.remove("board-dialog-open");
      scrim.hidden = true;
      if (restoreFocus) dialog.querySelector("summary").focus();
    }
    function openModal(dialog) {
      if (active === dialog) return;
      hideModal(false);
      for (const other of dialogs) if (other !== dialog) other.open = false;
      active = dialog;
      dialog.dataset.boardDialog = "";
      const modal = dialog.querySelector(".board-form");
      modal.setAttribute("role", "dialog");
      modal.setAttribute("aria-modal", "true");
      modal.setAttribute("aria-labelledby", modal.querySelector(".board-dialog-head h2").id);
      document.body.classList.add("board-dialog-open");
      scrim.hidden = false;
      modal.querySelector(".board-dialog-head button").focus();
    }
    function closeModal() {
      if (!active) return;
      active.open = false;
      hideModal(true);
    }
    dialogs.forEach((dialog, i) => {
      const modal = dialog.querySelector(".board-form");
      if (!modal) return;
      const head = document.createElement("div");
      head.className = "board-dialog-head";
      const title = document.createElement("h2");
      title.id = "board-dialog-title-" + i;
      title.textContent = dialog.classList.contains("board-column-menu")
        ? "Столбец «" + dialog.closest("[data-column]").querySelector("h2").textContent + "»"
        : dialog.classList.contains("board-card-editor")
          ? dialog.querySelector(".board-card-title").textContent
          : dialog.querySelector("summary").textContent.replace(/^\s*\+\s*/, "").trim();
      const close = document.createElement("button");
      close.type = "button";
      close.setAttribute("aria-label", "Закрыть диалог");
      close.textContent = "×";
      close.addEventListener("click", closeModal);
      head.append(title, close);
      modal.prepend(head);
      dialog.addEventListener("toggle", () => {
        if (mobile.matches && dialog.open) openModal(dialog);
        else if (active === dialog) hideModal(true);
      });
    });
    scrim.addEventListener("click", closeModal);
    function syncModal() {
      if (!mobile.matches) hideModal(false);
      else {
        const opened = dialogs.find(d => d.open && d.querySelector(".board-form"));
        if (opened) openModal(opened);
      }
    }
    if (mobile.addEventListener) mobile.addEventListener("change", syncModal);
    else mobile.addListener?.(syncModal);
    syncModal();
    document.addEventListener("keydown", event => {
      if (!active) return;
      if (event.key === "Escape") {
        event.preventDefault();
        closeModal();
      } else if (event.key === "Tab") {
        const focusables = [...active.querySelector(".board-form").querySelectorAll("button, input:not([type=hidden]), select, textarea, a[href]")].filter(el => !el.disabled && !el.hidden && el.tabIndex >= 0);
        if (!focusables.length) return;
        const first = focusables[0], last = focusables[focusables.length - 1];
        if (event.shiftKey && document.activeElement === first) {
          event.preventDefault();
          last.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first.focus();
        }
      }
    });
  }
  const scroll = document.querySelector(".board-scroll");
  const form = document.querySelector(".board-move-form");
  if (!scroll || !form) return;

  const track = scroll.querySelector(".board-track");
  track.setAttribute("data-draggable", "");
  let drag;

  function clearDrop(state) {
    state.column?.removeAttribute("data-drop");
    state.marker?.removeAttribute("data-drop");
    state.column = null;
    state.marker = null;
    state.before = "";
  }

  function showDrop(state) {
    clearDrop(state);
    const column = document.elementFromPoint(state.x, state.y)?.closest("[data-column]");
    if (!column || !track.contains(column)) return;

    const cards = column.querySelector(".board-cards");
    const before = [...cards.querySelectorAll("[data-card]:not([hidden])")].find(card => {
      const rect = card.getBoundingClientRect();
      return card !== state.card && state.y < rect.top + rect.height / 2;
    });
    state.column = column;
    state.before = before?.dataset.card || "";
    state.marker = before || cards;
    column.setAttribute("data-drop", "");
    state.marker.setAttribute("data-drop", "");
  }

  function scrollDrag() {
    if (!drag?.preview) return;
    const bounds = scroll.getBoundingClientRect();
    const edge = 36;
    const previous = scroll.scrollLeft;
    if (drag.x >= bounds.left && drag.x < bounds.left + edge) scroll.scrollLeft -= 10;
    if (drag.x <= bounds.right && drag.x > bounds.right - edge) scroll.scrollLeft += 10;
    if (previous !== scroll.scrollLeft) showDrop(drag);
    drag.frame = requestAnimationFrame(scrollDrag);
  }

  track.addEventListener("pointerdown", event => {
    const grip = event.target.closest(".board-grip");
    if (!grip || !event.isPrimary || event.button !== 0) return;

    drag = {
      id: event.pointerId,
      grip,
      card: grip.closest("[data-card]"),
      startX: event.clientX,
      startY: event.clientY,
    };
    grip.setPointerCapture(event.pointerId);
  });

  track.addEventListener("pointermove", event => {
    if (drag?.id !== event.pointerId) return;
    drag.x = event.clientX;
    drag.y = event.clientY;

    if (!drag.preview) {
      if (Math.hypot(drag.x - drag.startX, drag.y - drag.startY) < 6) return;
      drag.preview = document.createElement("div");
      drag.preview.className = "board-drag-preview";
      drag.preview.setAttribute("aria-hidden", "true");
      drag.preview.textContent = drag.card.querySelector(".board-card-title").textContent;
      document.body.append(drag.preview);
      drag.card.setAttribute("data-dragging", "");
      drag.frame = requestAnimationFrame(scrollDrag);
    }
    drag.preview.style.transform = `translate(${drag.x + 12}px, ${drag.y + 12}px)`;
    showDrop(drag);
  });

  function finish(state, drop) {
    drag = undefined;
    if (!state.preview) return;

    const column = state.column?.dataset.column;
    const before = state.before;
    cancelAnimationFrame(state.frame);
    clearDrop(state);
    state.preview.remove();
    state.card.removeAttribute("data-dragging");
    if (state.grip.hasPointerCapture(state.id)) state.grip.releasePointerCapture(state.id);
    if (!drop || !column) return;

    form.elements.card.value = state.card.dataset.card;
    form.elements.column.value = column;
    form.elements.before.value = before;
    form.requestSubmit();
  }

  for (const type of ["pointerup", "pointercancel", "lostpointercapture"]) {
    track.addEventListener(type, event => {
      if (drag?.id !== event.pointerId) return;
      if (event.type === "pointerup" && drag.preview) {
        drag.x = event.clientX;
        drag.y = event.clientY;
        showDrop(drag);
      }
      finish(drag, event.type === "pointerup");
    });
  }

  track.addEventListener("click", event => {
    const grip = event.target.closest(".board-grip");
    if (!grip || event.detail !== 0) return;
    const editor = grip.closest("[data-card]").querySelector(".board-card-editor");
    editor.open = true;
    editor.querySelector("select").focus();
  });

  document.addEventListener("keydown", event => {
    if (event.key === "Escape" && drag?.preview) finish(drag, false);
  });
})();
