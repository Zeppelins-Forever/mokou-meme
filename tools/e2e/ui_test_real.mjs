// Checks the fixes from round two against the real-data library on :8017.
const B = "http://127.0.0.1:8017";
const fs = await import("node:fs");
const targets = await (await fetch("http://127.0.0.1:9222/json/list")).json();
const ws = new WebSocket(targets.find((t) => t.type === "page").webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener("open", r, { once: true }));
let id = 0;
const pending = new Map();
const errors = [];
ws.addEventListener("message", (ev) => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
  if (m.method === "Runtime.exceptionThrown") errors.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
});
const send = (method, params = {}) => new Promise((r) => { const i = ++id; pending.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function ev(expr) {
  const r = await send("Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true });
  if (r.result.exceptionDetails) throw new Error(expr + ": " + JSON.stringify(r.result.exceptionDetails));
  return r.result.result.value;
}
async function shot(name) { const r = await send("Page.captureScreenshot", { format: "png" }); fs.writeFileSync(`/tmp/r2-${name}.png`, Buffer.from(r.result.data, "base64")); }
async function go(url) { await send("Page.navigate", { url }); await sleep(1500); }
let fails = 0;
const check = (n, ok, d = "") => { console.log(`${ok ? "PASS" : "FAIL"} ${n}${d ? " — " + d : ""}`); if (!ok) fails++; };
await send("Runtime.enable");
await send("Page.enable");

const STOP = "c95059f41e589ac72cd741959a7febb5"; // post 4211218, two notes

// 1. Card icon buttons.
await go(B + "/");
check("card has copy + download icons", await ev(`(() => { const a = document.querySelector('.card .card-actions'); return !!a && a.querySelectorAll('.act').length === 2 && !!a.querySelector('a[download]') && !!a.querySelector('svg'); })()`));
const actSize = await ev(`(() => { const r = document.querySelector('.card .act').getBoundingClientRect(); return [r.width, r.height]; })()`);
check("icon buttons are small", actSize[0] <= 30 && actSize[1] <= 30, JSON.stringify(actSize));
const dl = await fetch(B + await ev(`document.querySelector('.card a[download]').getAttribute('href')`));
check("download link serves an attachment", dl.ok && (dl.headers.get("content-disposition") || "").includes("attachment"));
await ev(`document.querySelector('.card').dispatchEvent(new MouseEvent('mouseover', {bubbles:true}))`);
await shot("cards");

// 2. Note reader below the image.
await go(B + "/m/" + STOP);
check("reader hidden at first", await ev(`document.querySelector('.note-reader').hidden`));
await ev(`document.querySelectorAll('.note-box')[1].click()`);
await sleep(200);
const reader = await ev(`(() => { const r = document.querySelector('.note-reader'); const img = document.querySelector('.stage img').getBoundingClientRect(); const rr = r.getBoundingClientRect(); return {hidden: r.hidden, text: r.textContent.slice(0, 200), below: rr.top >= img.bottom - 1, h: rr.height}; })()`);
check("tap shows full note below image", !reader.hidden && reader.text.includes("Note 2 of 2") && reader.below, JSON.stringify(reader));
check("long note scrolls inside reader", await ev(`(() => { const b = document.querySelector('.nr-body'); return b.scrollHeight > b.clientHeight && b.clientHeight < innerHeight * 0.45; })()`));
await ev(`document.querySelector('.nr-btn[data-nr="1"]').click()`);
check("next button cycles notes", (await ev(`document.querySelector('.nr-title').textContent`)) === "Note 1 of 2");
await shot("reader");
await ev(`document.querySelector('.nr-btn[data-nr="0"]').click()`);
check("close hides reader", await ev(`document.querySelector('.note-reader').hidden`));

// 3. Run AI now: busy state, header indicator, refresh on completion.
await ev(`document.querySelector('.panel.ai button[hx-post$="/retag"]').click()`);
await sleep(1500);
check("button turns into a busy message", (await ev(`document.querySelector('.panel.ai').textContent`)).includes("Tagging…"));
const pill = await ev(`(() => { const p = document.querySelector('#jobpill'); return {state: p.dataset.state, text: p.textContent.trim().replace(/\\s+/g, ' ')}; })()`);
check("header indicator shows running job", pill.state === "running" && pill.text.includes("AI tagging"), JSON.stringify(pill));
await ev(`document.querySelector('#jobpill summary').click()`);
await sleep(2500);
check("indicator dropdown stays open while polling", await ev(`document.querySelector('#jobpill details').open`));
await shot("pill");
let state = "running";
for (let i = 0; i < 200 && state === "running"; i++) { await sleep(2000); state = await ev(`document.querySelector('#jobpill').dataset.state`); }
await sleep(2500);
check("job finished", state === "done", state);
check("detail view refreshed with AI result", (await ev(`document.querySelector('.panel.ai').textContent`)).includes("Re-run AI"));
const toastText = await ev(`document.querySelector('#toast').textContent`);
check("completion toast", toastText.includes("Tagged"), toastText);
await shot("done");

// 4. Phone width: nothing wider than the screen, even with the Similar strip.
await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 2, mobile: true });
await go(B + "/m/" + STOP);
await sleep(1000);
const hasSimilar = await ev(`!!document.querySelector('.strip-row')`);
const widths = await ev(`[document.documentElement.scrollWidth, innerWidth]`);
check("phone: no sideways scrolling on detail page", widths[0] <= widths[1] + 1, `${JSON.stringify(widths)} similar=${hasSimilar}`);
check("phone: similar strip present and scrolls inside itself", hasSimilar && await ev(`(() => { const r = document.querySelector('.strip-row'); return r.scrollWidth > r.clientWidth && r.getBoundingClientRect().right <= innerWidth + 1; })()`));
await shot("phone-meme");
await go(B + "/");
const w2 = await ev(`[document.documentElement.scrollWidth, innerWidth]`);
check("phone: grid page fits", w2[0] <= w2[1] + 1, JSON.stringify(w2));
await go(B + "/inbox");
const w3 = await ev(`[document.documentElement.scrollWidth, innerWidth]`);
check("phone: inbox fits", w3[0] <= w3[1] + 1, JSON.stringify(w3));
await shot("phone-inbox");

check("no JS errors", errors.length === 0, errors.join(" | "));
console.log(fails ? `${fails} FAILED` : "ALL PASSED");
process.exit(fails ? 1 : 0);
