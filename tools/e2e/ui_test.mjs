// Drives the mokou UI in headless Chrome over CDP and checks htmx flows.
const B = "http://127.0.0.1:8017";
const fs = await import("node:fs");

const targets = await (await fetch("http://127.0.0.1:9222/json/list")).json();
const page = targets.find((t) => t.type === "page");
const ws = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener("open", r, { once: true }));
let id = 0;
const pending = new Map();
const consoleErrors = [];
ws.addEventListener("message", (ev) => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
  if (m.method === "Runtime.exceptionThrown") consoleErrors.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
  if (m.method === "Runtime.consoleAPICalled" && m.params.type === "error") consoleErrors.push(m.params.args.map((a) => a.value).join(" "));
});
const send = (method, params = {}) => new Promise((r) => { const i = ++id; pending.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function evaluate(expr) {
  const r = await send("Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true });
  if (r.result.exceptionDetails) throw new Error(expr + ": " + JSON.stringify(r.result.exceptionDetails));
  return r.result.result.value;
}
async function shot(name) {
  const r = await send("Page.captureScreenshot", { format: "png" });
  fs.writeFileSync(`/tmp/ui-${name}.png`, Buffer.from(r.result.data, "base64"));
}
async function go(url) { await send("Page.navigate", { url }); await sleep(1200); }
async function key(k, code = k, text) {
  await send("Input.dispatchKeyEvent", { type: "keyDown", key: k, code, text, windowsVirtualKeyCode: k === "Enter" ? 13 : k.length === 1 ? k.toUpperCase().charCodeAt(0) : 0 });
  await send("Input.dispatchKeyEvent", { type: "keyUp", key: k, code });
}
let failures = 0;
function check(name, ok, detail = "") { console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail ? " — " + detail : ""}`); if (!ok) failures++; }

await send("Runtime.enable");
await send("Page.enable");
await send("Browser.grantPermissions", { origin: B, permissions: ["clipboardReadWrite", "clipboardSanitizedWrite"] }).catch(() => {});

// 1. Live search via htmx.
await go(B + "/");
check("htmx loaded", await evaluate("typeof htmx === 'object' && htmx.version"), await evaluate("htmx.version"));
check("grid shows all", (await evaluate("document.querySelectorAll('.grid .card').length")) === 16);
await evaluate("document.querySelector('#q').focus()");
await send("Input.insertText", { text: "stop rite there" });
await sleep(900);
const first = await evaluate("document.querySelector('.grid .card .cap')?.textContent");
check("live typo search", first && first.includes("Stop, stop"), first);
check("URL updated", (await evaluate("location.search")).includes("stop"), await evaluate("location.search"));

// 2. Enter in the search box copies the top result and records a pick.
await key("Enter");
await sleep(800);
const toastText = await evaluate("document.querySelector('#toast').textContent");
check("enter copies top result", /Copied|Copy failed|HTTPS/.test(toastText), toastText);

// 3. Open the detail dialog.
await evaluate("document.querySelector('.grid .card .open').click()");
await sleep(900);
check("dialog opens", await evaluate("document.querySelector('#viewer').open"));
check("notes panel in dialog", (await evaluate("document.querySelector('#viewer .note')?.textContent || ''")).includes("Ma Baoguo"));
const boxOK = await evaluate(`(() => { const st = document.querySelector('#viewer .stage'); const img = st.querySelector('img'); const b = st.querySelector('.note-box');
  if (!b) return 'no box'; const r1 = img.getBoundingClientRect(), r2 = b.getBoundingClientRect();
  return Math.abs((r2.left - r1.left) / r1.width - 60/420) < 0.02 && Math.abs((r2.top - r1.top) / r1.height - 345/420) < 0.02 ? 'ok' : JSON.stringify([r1, r2]); })()`);
check("note box aligned to image", boxOK === "ok", boxOK);
await shot("dialog");

// 4. Add a tag inside the dialog; the dialog re-renders.
await evaluate(`(() => { const i = document.querySelector('#viewer input[name=tags]'); i.value = 'kungfu, teacher ma'; i.form.requestSubmit(); })()`);
await sleep(900);
check("tag added", (await evaluate("[...document.querySelectorAll('#viewer .chip.user')].map(c => c.textContent).join(',')")).includes("kungfu"));
// Reject an AI tag.
await evaluate(`document.querySelector('#viewer .chip.ai .x').click()`);
await sleep(800);
check("AI tag rejected", (await evaluate("document.querySelectorAll('#viewer .chip.rejected').length")) >= 1);
await evaluate("document.querySelector('#viewer').close()");
await sleep(900);

// 5. Folder filter: same-named folders.
await go(B + "/?q=" + encodeURIComponent("in:funny"));
check("in:funny finds both funny folders", (await evaluate("document.querySelectorAll('.grid .card').length")) === 2);
await evaluate(`[...document.querySelectorAll('.tree a')].find(a => a.title === 'work/funny').click()`);
await sleep(1200);
check("tree click filters to one folder", (await evaluate("document.querySelectorAll('.grid .card').length")) === 1, await evaluate("location.search"));
check("folder filter chip shown", (await evaluate("document.querySelector('.chip.filter.folder')?.textContent || ''")).includes("work/funny"));

// 6. Bulk: select two in the inbox folder and add a tag.
await go(B + "/?q=" + encodeURIComponent("in:/_inbox") + "&sort=name");
const n0 = await evaluate("document.querySelectorAll('.grid .card').length");
await evaluate(`(() => { const c = document.querySelectorAll('.grid .sel'); c[0].click(); c[1].click(); })()`);
await sleep(200);
check("bulk bar visible", await evaluate("getComputedStyle(document.querySelector('.bulkbar')).display") === "flex");
check("selection count", (await evaluate("document.querySelector('#selcount').textContent")) === "2 selected");
await evaluate(`(() => { document.querySelector('.bulkbar input[name=bulk_tags]').value = 'bulk test'; [...document.querySelectorAll('.bulkbar button')].find(b => b.textContent === 'Add tags').click(); })()`);
await sleep(1500);
const bulkToast = await evaluate("document.querySelector('#toast').textContent");
check("bulk add tags", bulkToast.includes("Added bulk test to 2"), bulkToast);
const tagged = await (await fetch(B + "/results?q=" + encodeURIComponent('tag:"bulk test"'))).text();
check("bulk tags searchable", (tagged.match(/class="card[" ]/g) || []).length === 2);

// 7. Infinite scroll with a small page: use offset URL directly.
const more = await (await fetch(B + "/results?offset=10&sort=name")).text();
check("next page fragment", (more.match(/class="card[" ]/g) || []).length === 6 && !more.includes("resinfo"));

// 8. Sensitive blur and reveal.
await go(B + "/?q=is:sensitive");
check("sensitive blurred", (await evaluate("document.querySelectorAll('.card.nsfw').length")) === 2);
await evaluate("document.querySelector('.card.nsfw .open').click()");
await sleep(400);
check("first click reveals, does not open", (await evaluate("document.querySelector('.card.nsfw').classList.contains('revealed') && !document.querySelector('#viewer').open")));
// Turn blurring off via the header checkbox.
await evaluate("document.querySelector('.pref input[name=hide]').click()");
await sleep(1500);
check("blur preference off", (await evaluate("document.querySelectorAll('.card.nsfw').length")) === 0);
await evaluate("document.querySelector('.pref input[name=hide]').click()");
await sleep(1500);

// 9. Inbox: number key sorts.
await go(B + "/inbox");
const before = await evaluate("document.querySelector('.inbox-head .muted').textContent");
const target = await evaluate("document.querySelector('[data-key=\"1\"]').textContent.trim()");
await key("1", "Digit1", "1");
await sleep(1200);
const after = await evaluate("document.querySelector('.inbox-head .muted').textContent");
check("inbox number key moves image", parseInt(after) === parseInt(before) - 1, `${before} -> ${after} (${target})`);
await shot("inbox");

// 10. Keyboard nav on the grid.
await go(B + "/?sort=name");
await evaluate("document.activeElement.blur()");
await key("ArrowRight", "ArrowRight");
await key("ArrowRight", "ArrowRight");
check("arrow keys focus cards", (await evaluate("[...document.querySelectorAll('.grid .card')].findIndex(c => c.classList.contains('focused'))")) === 1);
await key("o", "KeyO", "o");
await sleep(900);
check("o opens focused card", await evaluate("document.querySelector('#viewer').open"));
await shot("dialog2");
await evaluate("document.querySelector('#viewer').close()");

// 11. Jobs page polling and a rescan job.
await go(B + "/jobs");
await evaluate(`[...document.querySelectorAll('form')].find(f => f.querySelector('input[value=rescan]')).requestSubmit()`);
await sleep(2500);
check("rescan job runs", (await evaluate("document.querySelector('#jobstatus').textContent")).includes("rescan"));

// 12. Light theme.
await go(B + "/");
await evaluate("document.querySelector('.pref button[name=theme]').click()");
await sleep(1500);
check("light theme", (await evaluate("document.documentElement.dataset.theme")) === "light");
await shot("light");
await evaluate("document.querySelector('.pref button[name=theme]').click()");
await sleep(1200);

// 13. Mobile layout.
await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 2, mobile: true });
await go(B + "/");
await shot("mobile");
check("mobile: grid visible on first screen", (await evaluate("document.querySelector('.grid').getBoundingClientRect().top")) < 600, String(await evaluate("document.querySelector('.grid').getBoundingClientRect().top")));

check("no JS errors", consoleErrors.length === 0, consoleErrors.join(" | "));
console.log(failures ? `${failures} FAILED` : "ALL PASSED");
ws.close();
process.exit(failures ? 1 : 0);
