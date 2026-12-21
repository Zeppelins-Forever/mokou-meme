// mokou: the little JavaScript htmx can't do. Clipboard, keyboard,
// selection, sensitive-image reveal, paste/drop upload, and toasts.
(() => {
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => Array.from(r.querySelectorAll(s));

  // ---- toast ----
  let toastTimer;
  function toast(msg) {
    const t = $("#toast");
    if (!t || !msg) return;
    t.textContent = msg;
    t.classList.add("show");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.remove("show"), 2600);
  }
  document.addEventListener("toast", (e) => toast(e.detail && e.detail.value));

  // ---- copy / share ----
  const query = () => ($("#q") ? $("#q").value : "");
  function pick(md5) {
    const body = new URLSearchParams({ md5, q: query() });
    fetch("/pick", { method: "POST", body }).catch(() => {});
  }
  async function copyImage(md5) {
    const url = `/png/${md5}`;
    if (!window.isSecureContext || !navigator.clipboard || !window.ClipboardItem) {
      toast("Copying images needs HTTPS. Opened the image instead.");
      window.open(url, "_blank");
      pick(md5);
      return;
    }
    try {
      const blob = fetch(url).then((r) => {
        if (!r.ok) throw new Error(r.statusText);
        return r.blob();
      });
      await navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]);
      toast("Copied");
      pick(md5);
    } catch (err) {
      toast("Copy failed: " + err.message);
    }
  }
  async function shareImage(md5) {
    try {
      const r = await fetch(`/png/${md5}`);
      const file = new File([await r.blob()], `${md5}.png`, { type: "image/png" });
      await navigator.share({ files: [file] });
      pick(md5);
    } catch (err) {
      if (err.name !== "AbortError") toast("Share failed: " + err.message);
    }
  }

  // ---- viewer dialog ----
  let dirty = false;
  const viewer = () => $("#viewer");
  function showShareButtons(root) {
    const canShare = !!(navigator.canShare && window.isSecureContext &&
      navigator.canShare({ files: [new File([""], "x.png", { type: "image/png" })] }));
    $$("[data-share]", root).forEach((b) => (b.hidden = !canShare));
  }
  document.addEventListener("htmx:after:swap", (e) => {
    const target = e.detail && e.detail.ctx && e.detail.ctx.target;
    if (!target) return;
    if (target.id === "viewer-body") {
      const d = viewer();
      if (d && !d.open) d.showModal();
      showShareButtons(target);
    }
    if (target.id === "results") {
      focusIndex = -1;
      updateSelCount();
    }
  });
  document.addEventListener("mokou:changed", () => (dirty = true));
  document.addEventListener("close", (e) => {
    if (e.target.id === "viewer" && dirty) {
      dirty = false;
      document.body.dispatchEvent(new CustomEvent("mokou:refresh", { bubbles: true }));
    }
  }, true);

  // ---- clicks ----
  document.addEventListener("click", (e) => {
    const t = e.target;
    const copy = t.closest("[data-copy]");
    if (copy) { e.preventDefault(); copyImage(copy.dataset.copy); return; }
    const share = t.closest("[data-share]");
    if (share) { e.preventDefault(); shareImage(share.dataset.share); return; }
    if (t.closest("[data-close]")) { viewer() && viewer().close(); return; }
    // Sensitive: the first click reveals instead of opening.
    const nsfw = t.closest(".nsfw:not(.revealed)");
    if (nsfw && (t.closest(".open") || t.closest(".reveal") || t.closest(".mini") || nsfw.classList.contains("viewer"))) {
      e.preventDefault();
      e.stopImmediatePropagation();
      nsfw.classList.add("revealed");
      return;
    }
    if (t.closest("[data-select-all]")) {
      $$(".grid .sel").forEach((c) => (c.checked = true));
      updateSelCount();
      return;
    }
    if (t.closest("[data-clear-selection]")) {
      $$(".sel").forEach((c) => (c.checked = false));
      updateSelCount();
      return;
    }
    // Click outside the dialog content closes it.
    if (t.id === "viewer") viewer().close();
  }, true);

  // ---- selection (shift-click selects a range) ----
  let lastSel = null;
  document.addEventListener("click", (e) => {
    const box = e.target.closest(".sel");
    if (!box) return;
    const all = $$(".grid .sel");
    if (e.shiftKey && lastSel && all.includes(lastSel)) {
      const [a, b] = [all.indexOf(lastSel), all.indexOf(box)].sort((x, y) => x - y);
      for (let i = a; i <= b; i++) all[i].checked = box.checked;
    }
    lastSel = box;
    updateSelCount();
  });
  function updateSelCount() {
    const n = $$(".sel:checked").length;
    const el = $("#selcount");
    if (el) el.textContent = `${n} selected`;
  }
  document.addEventListener("mokou:refresh", () => setTimeout(updateSelCount, 300));

  // ---- keyboard ----
  let focusIndex = -1;
  const cards = () => $$(".grid .card");
  function focusCard(i) {
    const cs = cards();
    if (!cs.length) return;
    i = Math.max(0, Math.min(cs.length - 1, i));
    cs.forEach((c) => c.classList.remove("focused"));
    focusIndex = i;
    cs[i].classList.add("focused");
    cs[i].scrollIntoView({ block: "nearest" });
  }
  function columns() {
    const cs = cards();
    if (cs.length < 2) return 1;
    const top = cs[0].offsetTop;
    let n = 0;
    while (n < cs.length && cs[n].offsetTop === top) n++;
    return n || 1;
  }
  const typing = (el) => el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT" || el.isContentEditable);

  document.addEventListener("keydown", (e) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const inSearch = document.activeElement && document.activeElement.id === "q";
    const dialogOpen = viewer() && viewer().open;

    // Inbox: number keys move the image, s skips, t trashes.
    if ($("#inbox") && !typing(document.activeElement)) {
      const b = $(`#inbox [data-key="${e.key}"]`) || (e.key === "t" && $("#inbox .btn.danger"));
      if (b) { e.preventDefault(); b.click(); return; }
    }
    if (inSearch) {
      if (e.key === "Enter") {
        e.preventDefault();
        const c = cards()[Math.max(focusIndex, 0)];
        if (c) copyImage(c.dataset.md5);
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        document.activeElement.blur();
        focusCard(0);
      }
      return;
    }
    if (typing(document.activeElement)) return;
    if (e.key === "/" ) { e.preventDefault(); const q = $("#q"); q && (q.focus(), q.select()); return; }
    if (dialogOpen) {
      if (e.key === "c") { const m = $("#viewer .meme"); m && copyImage(m.dataset.md5); }
      return;
    }
    const cs = cards();
    if (!cs.length) return;
    const cols = columns();
    switch (e.key) {
      case "ArrowRight": e.preventDefault(); focusCard(focusIndex + 1); break;
      case "ArrowLeft": e.preventDefault(); focusCard(focusIndex - 1); break;
      case "ArrowDown": e.preventDefault(); focusCard(focusIndex + cols); break;
      case "ArrowUp":
        e.preventDefault();
        if (focusIndex - cols < 0) { const q = $("#q"); q && q.focus(); cs.forEach((c) => c.classList.remove("focused")); focusIndex = -1; }
        else focusCard(focusIndex - cols);
        break;
      case "Enter": case "c":
        if (focusIndex >= 0) { e.preventDefault(); copyImage(cs[focusIndex].dataset.md5); }
        break;
      case "o":
        if (focusIndex >= 0) { e.preventDefault(); cs[focusIndex].querySelector(".open").click(); }
        break;
      case "x":
        if (focusIndex >= 0) { e.preventDefault(); const b = cs[focusIndex].querySelector(".sel"); b.checked = !b.checked; updateSelCount(); }
        break;
      case "Escape":
        $$(".sel").forEach((c) => (c.checked = false)); updateSelCount();
        break;
    }
  });

  // ---- paste and drag-and-drop upload ----
  async function upload(files) {
    const imgs = Array.from(files).filter((f) => /^image\/(png|jpeg|gif|webp)$/.test(f.type));
    if (!imgs.length) return;
    const fd = new FormData();
    imgs.forEach((f, i) => fd.append("files", f, f.name && f.name !== "image.png" ? f.name : `pasted-${Date.now()}-${i}.png`));
    toast(`Uploading ${imgs.length}…`);
    const r = await fetch("/upload", { method: "POST", body: fd, headers: { "X-Requested-With": "fetch" } });
    let msg = r.ok ? "Uploaded" : "Upload failed";
    try {
      const h = JSON.parse(r.headers.get("HX-Trigger") || "{}");
      if (h.toast) msg = h.toast.value;
    } catch (_) {}
    toast(msg);
    document.body.dispatchEvent(new CustomEvent("mokou:refresh", { bubbles: true }));
    if ($("#inbox")) htmx.ajax("GET", "/inbox", { target: "#inbox" });
  }
  document.addEventListener("paste", (e) => {
    if (typing(document.activeElement)) return;
    const files = e.clipboardData && e.clipboardData.files;
    if (files && files.length) { e.preventDefault(); upload(files); }
  });
  let dragDepth = 0;
  const hasFiles = (e) => e.dataTransfer && Array.from(e.dataTransfer.types).includes("Files");
  document.addEventListener("dragenter", (e) => { if (hasFiles(e)) { dragDepth++; document.body.classList.add("dragging"); } });
  document.addEventListener("dragleave", () => { if (--dragDepth <= 0) { dragDepth = 0; document.body.classList.remove("dragging"); } });
  document.addEventListener("dragover", (e) => { if (hasFiles(e)) e.preventDefault(); });
  document.addEventListener("drop", (e) => {
    dragDepth = 0;
    document.body.classList.remove("dragging");
    if (hasFiles(e)) { e.preventDefault(); upload(e.dataTransfer.files); }
  });

  // Reset the hidden upload input so the same file can be chosen twice.
  document.addEventListener("htmx:after:request", (e) => {
    const el = e.detail && e.detail.ctx && e.detail.ctx.sourceElement;
    if (el && el.id === "upload-form") el.reset();
  });

  // ---- translation note reader ----
  // Pointing at (or tapping) a box shows that note in full below the image,
  // where long notes can scroll instead of spilling over the picture.
  const hoverable = window.matchMedia("(hover: hover)").matches;
  function readerFor(box) {
    const col = box.closest(".viewer-col");
    return col && col.querySelector(".note-reader");
  }
  function showNote(box) {
    const reader = readerFor(box);
    if (!reader) return;
    const boxes = $$(".note-box", box.closest(".stage"));
    boxes.forEach((b) => b.classList.toggle("active", b === box));
    const i = boxes.indexOf(box);
    reader.querySelector(".nr-title").textContent = boxes.length > 1 ? `Note ${i + 1} of ${boxes.length}` : "Translation note";
    reader.querySelector(".nr-body").innerHTML = box.querySelector(".note-body").innerHTML;
    reader.querySelector(".nr-body").scrollTop = 0;
    reader.hidden = false;
    reader._box = box;
  }
  function hideNote(reader) {
    reader.hidden = true;
    if (reader._box) $$(".note-box", reader._box.closest(".stage")).forEach((b) => b.classList.remove("active"));
    reader._box = null;
  }
  document.addEventListener("mouseover", (e) => {
    if (!hoverable) return;
    const box = e.target.closest(".note-box");
    if (box && readerFor(box) && readerFor(box)._box !== box) showNote(box);
  });
  document.addEventListener("click", (e) => {
    const box = e.target.closest(".note-box");
    if (box) {
      const r = readerFor(box);
      if (r && r._box === box && !r.hidden && !hoverable) hideNote(r);
      else showNote(box);
      return;
    }
    const btn = e.target.closest(".nr-btn");
    if (btn) {
      const reader = btn.closest(".note-reader");
      const step = Number(btn.dataset.nr);
      if (!step || !reader._box) { hideNote(reader); return; }
      const boxes = $$(".note-box", reader._box.closest(".stage"));
      showNote(boxes[(boxes.indexOf(reader._box) + step + boxes.length) % boxes.length]);
    }
  });
  document.addEventListener("keydown", (e) => {
    const box = e.target.closest && e.target.closest(".note-box");
    if (box && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); showNote(box); }
  });

  // ---- strip arrows ----
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-strip]");
    if (!b) return;
    const row = b.closest(".strip").querySelector(".strip-row");
    row.scrollBy({ left: Number(b.dataset.strip) * row.clientWidth * 0.8, behavior: "smooth" });
  });

  // ---- background jobs ----
  // The header indicator polls the server. When a job finishes, refresh
  // what is on screen so new tags appear without reloading the page.
  let lastJob = { id: "", state: "" };
  function watchJobs() {
    const p = $("#jobpill");
    if (!p) return;
    const id = p.dataset.job || "", state = p.dataset.state || "";
    if (id === lastJob.id && lastJob.state === "running" && (state === "done" || state === "failed")) {
      toast(state === "failed" ? "Background task failed; see the indicator at the top" : (p.dataset.summary || "Done"));
      document.body.dispatchEvent(new CustomEvent("mokou:refresh", { bubbles: true }));
      const m = $("#viewer-body .meme");
      if (m && (viewer() ? viewer().open : true)) htmx.ajax("GET", `/m/${m.dataset.md5}`, { target: "#viewer-body" });
    }
    lastJob = { id, state };
  }
  setInterval(watchJobs, 1000);
  document.addEventListener("mokou:job", () => setTimeout(watchJobs, 600));

  showShareButtons(document);
  // Folders and filters start open on wide screens, closed on phones.
  if (window.matchMedia("(min-width: 901px)").matches) {
    $$("[data-desktop-open]").forEach((d) => (d.open = true));
  }
})();
