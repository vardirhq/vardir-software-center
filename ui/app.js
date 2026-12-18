const $ = (id) => document.getElementById(id);
const dialog = $("dialog");
const escapeText = (str) =>
  String(str ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
const icons = {
  star: "M12 2l2.7 7.2 7.3 2.8-7.3 2.8L12 22l-2.7-7.2L2 12l7.3-2.8Z",
  download: "M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5",
  open: "M6 18 18 6M7 6h11v11",
  close: "M6 6l12 12M6 18 18 6",
  check: "M5 12.5l4.5 4.5L19 7",
  prev: "M15 6l-6 6 6 6",
  next: "M9 6l6 6-6 6",
  search: "M17 17l4 4M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0",
  filter:
    "M3 7h4m4 0h10M3 17h10m4 0h4M11 7a2 2 0 1 1-4 0 2 2 0 0 1 4 0M17 17a2 2 0 1 1-4 0 2 2 0 0 1 4 0",
  gear: "M10 2h4l.7 2.8 2.1 1.3 2.8-.8 2 3.4-2 2v2.6l2 2-2 3.4-2.8-.8-2.1 1.3L14 22h-4l-.7-2.8-2.1-1.3-2.8.8-2-3.4 2-2v-2.6l-2-2 2-3.4 2.8.8 2.1-1.3ZM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0",
  monitor: "M3 4h18v13H3ZM8 21h8m-4-4v4",
  refresh:
    "M3 11a9 9 0 0 1 15-6l3 3m0-6v6h-6M21 13a9 9 0 0 1-15 6l-3-3m0 6v-6h6",
};
const icon = (name) =>
  '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="' +
  icons[name] +
  '"/></svg>';
$("magnify").innerHTML = icon("search");
$("filterIcon").innerHTML = icon("filter");
$("settings").innerHTML = icon("gear");
const token = location.hash.slice(1) || sessionStorage.getItem("session");
if (token) {
  sessionStorage.setItem("session", token);
  history.replaceState(null, "", location.pathname);
}
async function api(Action, ID = "", SHA = "") {
  const response = await fetch("/api", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-Center-Token": token || "",
    },
    body: JSON.stringify({ Action, ID, SHA }),
  });
  if (!response.ok) throw Error(await response.text());
  return response.json();
}
let apps = [],
  tab = "Discover",
  slide = 0,
  system = "",
  root = "",
  version = "",
  settings = {},
  selfInstalled = false,
  center = null,
  busy = false,
  checking = false,
  checked = false,
  job = null;
const features = ["kyst", "skald-v2", "hodd"];
const project = (id) => "https://github.com/vardirhq/" + id;
const updated = (a) => a.Installed && a.Latest && a.Installed.SHA !== a.Latest;
const find = (id) => apps.find((a) => a.ID === id);
const label = (a) =>
  !a.Supported
    ? "Details"
    : a.Missing?.length && (!a.Installed || updated(a))
      ? "Requirements"
      : updated(a)
        ? "Update"
        : a.Installed
          ? a.Kind.endsWith("CLI")
            ? "Usage"
            : "Open"
          : "Install";
const size = (n) =>
  n > 1048576
    ? (n / 1048576).toFixed(1) + " MiB"
    : Math.ceil(n / 1024) + " KiB";
const platform = (id) =>
  ({ linux: "Linux", darwin: "macOS", windows: "Windows", android: "Android" })[
    id
  ] || id;
const mockups = new Set([
  "sindri-pixel",
  "fattern",
  "tunga",
  "borough",
  "nuvibe-music-player",
  "spor",
  "fallback-manual",
  "varde",
  "friskr",
  "geyma-mobile",
  "deploid",
]);
function art(a) {
  if (!a.Art)
    return (
      '<div class="letter hue' +
      (a.Name.length % 4) +
      '">' +
      escapeText(a.Name.slice(0, 2)) +
      "</div>"
    );
  const desc = mockups.has(a.ID)
    ? "Concept mockup"
    : a.ID === "kyst"
      ? "Kyst screenshot"
      : "Project preview";
  return (
    '<img loading="lazy" src="' +
    a.Art +
    '" alt="' +
    desc +
    '">' +
    (mockups.has(a.ID) ? '<span class="mock">Mockup</span>' : "")
  );
}
function action(a) {
  const active = job?.Running && job.ID === a.ID;
  return (
    '<button class="primary" data-action="' +
    a.ID +
    '" ' +
    (active ? "disabled" : "") +
    ">" +
    (!a.Installed && a.Supported && !a.Missing?.length
      ? icon("download")
      : "") +
    (active ? "Installing…" : label(a)) +
    "</button>"
  );
}
function feature() {
  const a = find(features[slide]);
  $("feature").innerHTML =
    `<img class="cover" src="${a.Art}" alt=""><div class="shade"></div><div class="copy"><div class="tag">${icon("star")} Featured app</div><h2>${a.Name}</h2><p>${a.Summary}</p><div class="row">${action(a)}<button class="secondary" data-info="${a.ID}">View details</button></div></div>
 <div class="slides"><button aria-label="Previous feature" data-slide="-1">${icon("prev")}</button>${features.map((id, i) => '<button class="dot" aria-label="Feature ' + find(id).Name + '" aria-pressed="' + (slide === i) + '" data-index="' + i + '"></button>').join("")}<button aria-label="Next feature" data-slide="1">${icon("next")}</button></div>`;
}
function render() {
  const installed = apps.filter((a) => a.Installed),
    updates = installed.filter(updated);
  $("installed").textContent = installed.length;
  $("updates").textContent = updates.length || "";
  for (const button of document.querySelectorAll("nav button"))
    button.setAttribute(
      "aria-current",
      tab === button.dataset.tab ? "page" : "false",
    );
  const term = $("search").value.toLowerCase().trim(),
    category = $("category").value;
  const discover = tab === "Discover",
    showFeature = discover && !term && !category;
  $("feature").hidden = !showFeature;
  if (showFeature) feature();
  else $("feature").replaceChildren();
  $("check").hidden = discover;
  $("check").disabled = checking || !installed.length || busy;
  $("check").textContent = checking ? "Checking…" : "Check for updates";
  let list = discover ? apps : tab === "Installed" ? installed : updates;
  if (showFeature) {
    const current = find(features[slide]);
    list = list.filter((a) => a !== current);
    list.splice(5, 0, current);
  }
  const matches = (a) =>
    category === "ready"
      ? a.Supported && !a.Installed && !a.Missing?.length
      : category === "available"
        ? a.Supported
        : !category || category === a.Category;
  list = list.filter(
    (a) =>
      matches(a) &&
      [a.ID, a.Name, a.Category, a.Summary, a.Kind]
        .join(" ")
        .toLowerCase()
        .includes(term),
  );
  $("heading").innerHTML =
    (discover
      ? term
        ? "Search results"
        : category
          ? $("category").selectedOptions[0].text
          : "All software"
      : tab) +
    " <span>" +
    list.length +
    "</span>";
  $("grid").innerHTML = list
    .map(
      (
        a,
      ) => `<article><button class="info" data-info="${a.ID}"><div class="art">${art(a)}</div>
 <div class="body"><div class="tag">${a.Category}</div><h3>${a.Name}</h3><p>${a.Summary}</p></div></button>
 <div class="foot"><span>${a.Installed ? (updated(a) ? "Update available" : "Installed · " + a.Installed.SHA.slice(0, 8)) : a.Platform ? platform(a.Platform) : a.Kind === "Project" ? "View on GitHub" : a.Kind === "Web" || a.Kind.endsWith(" web") ? "Local web app" : a.Kind.endsWith("CLI") ? "Command line" : "Desktop"}</span>${action(a)}</div></article>`,
    )
    .join("");
  if (!list.length) {
    const reason =
      term || category
        ? "No matching software"
        : tab === "Updates" && installed.length
          ? checking
            ? "Checking installed apps…"
            : checked
              ? "You’re up to date"
              : "Check for new versions"
          : "No software installed yet";
    $("grid").innerHTML =
      '<div class="empty"><h2>' +
      reason +
      '</h2><button data-tab="Discover">Browse all software →</button></div>';
  }
}
function note(text = "", error = false, extra = "") {
  $("notice").hidden = !text;
  $("notice").className = error ? "error" : "";
  $("notice").innerHTML =
    "<span>" +
    escapeText(text) +
    "</span>" +
    extra +
    (busy
      ? '<div class="loader"></div>'
      : '<button aria-label="Dismiss" data-dismiss>' +
        icon("close") +
        "</button>");
}
const clock = (ms) => {
  const s = Math.max(0, Math.floor(ms / 1000));
  return Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
};
// The banner for an install or update job: what, which step, how long, and
// the latest line of output while it runs.
function progress(j) {
  const a = find(j.ID);
  const name = j.Name || a?.Name || "Software Center";
  const self = j.ID === selfID;
  const done = !j.Running && !j.Error;
  // Installs and center updates count steps; other jobs, such as opening an
  // app as administrator, describe themselves in Status.
  const build = self || j.Total > 0;
  const title = !build
    ? j.Status
    : j.Running
      ? (self ? "Updating " : a?.Installed ? "Updating " : "Installing ") + name
      : j.Error
        ? "Couldn’t " + (self ? "update " : "install ") + name
        : j.Status;
  const elapsed = j.Started ? clock(Date.now() - j.Started) : "";
  const meta = j.Running
    ? (j.Total ? "Step " + Math.max(j.Step, 1) + " of " + j.Total : "") +
      (j.Total && elapsed ? " · " : "") +
      elapsed
    : done && elapsed
      ? "Took " + elapsed
      : "";
  const phase = j.Error
    ? j.Error.split("\n")[0]
    : j.Running && build
      ? j.Status
      : j.Detail;
  const finished = j.Running ? Math.max(j.Step - 1, 0) : j.Total;
  const track = j.Error
    ? ""
    : j.Total
      ? `<div class="track"><div class="fill" style="width:${(finished / j.Total) * 100}%"></div>${j.Running ? `<div class="current" style="left:${(finished / j.Total) * 100}%;width:${100 / j.Total}%"></div>` : ""}</div>`
      : j.Running
        ? '<div class="track"><div class="loader"></div></div>'
        : "";
  const actions = j.Running
    ? ""
    : (j.Error
        ? '<button class="ghost" data-failure>Show error</button>'
        : a && a.Installed
          ? `<button class="ghost" data-launch="${a.ID}">${a.Kind.endsWith("CLI") ? "Usage" : "Open"}</button>`
          : "") +
      '<button aria-label="Dismiss" data-dismiss>' +
      icon("close") +
      "</button>";
  const n = $("notice");
  n.hidden = false;
  n.className = "progress" + (j.Error ? " error" : done ? " done" : "");
  n.innerHTML = `<div class="thumb">${self || !a ? '<img src="mark.svg" alt="">' : art(a)}</div>
 <div class="text"><div class="line"><strong>${done ? icon("check") : ""}${escapeText(title)}</strong><span class="meta">${meta}</span></div>
 ${phase ? `<div class="phase">${escapeText(phase)}</div>` : ""}${j.Running ? `<div class="detail">${escapeText(j.Detail || " ")}</div>` : ""}</div>
 ${actions ? '<div class="actions">' + actions + "</div>" : ""}${track}`;
}
function modal(title, body) {
  dialog.innerHTML =
    '<button class="close" aria-label="Close" data-close>' +
    icon("close") +
    '</button><h2 id="title">' +
    escapeText(title) +
    "</h2>" +
    body;
  if (!dialog.open) dialog.showModal();
}
function failure(e) {
  modal(
    "Couldn’t complete operation",
    "<pre>" +
      escapeText(e.message) +
      '</pre><button class="secondary" data-close>Close</button>',
  );
}
function details(a) {
  const r = a.Installed;
  const missing = a.Missing?.length
    ? "Missing — " + a.Missing.join(", ")
    : "";
  const command = a.Kind === "Node CLI" || a.Kind === "pnpm CLI" ? "node " : "";
  const setup = setupNote(a);
  const extra =
    a.Kind === "Tauri"
      ? "Requires Tauri 2 development libraries for your system."
      : a.Kind === "Electron"
        ? "Native modules may require a compiler and Python."
        : "";
  const path = a.Kind.endsWith("CLI")
    ? (system === "windows" && !command ? "& " : "") +
      command +
      '"' +
      a.Path +
      '"'
    : a.Path;
  const where = a.Command
    ? `<p>Run <code>${escapeText(a.Command)}</code> in a terminal.${a.CommandOnPath ? "" : " ~/.local/bin is not on your PATH yet. Add it to run the command by name, or use the full path:"}</p>`
    : a.Menu
      ? "<p>Open it from your app menu or from here.</p>"
      : "";
  const meta = r
    ? `<p>Installed ${r.Date.slice(0, 10)} · ${size(r.Size)} · ${r.SHA.slice(0, 8)}</p>${where}<code>${escapeText(path)}</code>`
    : "";
  const admin = a.Admin
    ? "<p>Runs as administrator. Installing, opening, updating and removing ask for your password.</p>"
    : "";
  const guides = {
    node: "https://nodejs.org/en/download",
    npm: "https://nodejs.org/en/download",
    cargo: "https://rustup.rs/",
    rustc: "https://rustup.rs/",
    bun: "https://bun.sh/",
    "pkg-config": "https://v2.tauri.app/start/prerequisites/#linux",
    "webkit2gtk-4.1": "https://v2.tauri.app/start/prerequisites/#linux",
  };
  const links = [...new Set((a.Missing || []).map((t) => guides[t]))]
    .map(
      (url) =>
        '<a rel="noreferrer" target="_blank" href="' +
        url +
        '">' +
        new URL(url).hostname +
        " ↗</a>",
    )
    .join(" · ");
  const tools = a.Supported
    ? `<p>${a.Tools.length ? "Build tools · " + a.Tools.join(", ") : "Runs locally in your browser. No build tools needed."}</p>${setup}${missing ? '<p class="error">' + escapeText(missing) + "</p>" + (a.Hint ? "<p>Install it with your package manager, then reopen this:</p><pre>" + escapeText(a.Hint) + "</pre>" : "") + "<p>" + links + "</p>" : ""}`
    : "<p>" +
      (a.Platform && a.Platform !== system
        ? "Designed for " + platform(a.Platform) + ". "
        : "") +
      "This project is available through its repository.</p>";
  modal(
    a.Name,
    `<div class="art">${art(a)}</div><div class="tag">${a.Category} · ${a.Kind}</div><p>${a.Summary}</p>${tools}${extra ? "<p>" + extra + "</p>" : ""}${admin}${meta}
 <div class="row">${a.Supported && (!missing || (r && !updated(a))) && (!r || !a.Kind.endsWith("CLI") || updated(a)) ? action(a) : ""}${r && updated(a) && !a.Kind.endsWith("CLI") ? '<button class="secondary" data-launch="' + a.ID + '">Open</button>' : ""}<a class="secondary" rel="noreferrer" target="_blank" href="${project(a.ID)}">GitHub ↗</a>
 ${r ? '<button class="danger" data-remove="' + a.ID + '">Remove</button>' : ""}</div>`,
  );
}
async function refresh() {
  const data = await api("state");
  apps = data.apps;
  system = data.platform;
  root = data.root;
  version = data.version;
  settings = data.settings;
  selfInstalled = data.selfInstalled;
  $("version").textContent = "Vardir Software Center · " + version;
  job = data.job;
  busy = job.Running;
  $("platform").innerHTML =
    icon("monitor") +
    platform(system) +
    " · " +
    (data.arch === "amd64" ? "x64" : data.arch);
  render();
}
async function launch(a) {
  if (a.Kind.endsWith("CLI")) return details(a);
  const url = await api("launch", a.ID);
  dialog.close();
  // Opening as administrator runs as a job while the password prompt is open.
  if (url && typeof url === "object") {
    job = url;
    return watch();
  }
  if (url)
    modal(
      a.Name + " is ready",
      '<p>Keep the center running while using this local web app.</p><a class="primary" target="_blank" rel="noreferrer" href="' +
        url +
        '">Open ' +
        a.Name +
        " ↗</a>",
    );
  else note("Started " + a.Name);
  return;
}
async function prepare(a) {
  if (!a.Supported) {
    details(a);
    return;
  }
  if (busy || checking)
    throw Error("Wait for the current operation to finish.");
  if (a.Installed && !updated(a)) return launch(a);
  if (a.Error) throw Error(a.Error);
  if (a.Missing?.length) {
    details(a);
    return;
  }
  modal(a.Name, '<p id="resolve">Checking the latest revision on GitHub…</p>');
  const pending = $("resolve");
  const sha = await api("check", a.ID);
  if (!pending.isConnected || !dialog.open) return;
  if (a.Installed?.SHA === sha) {
    a.Latest = sha;
    render();
    details(a);
    return;
  }
  a.Latest = sha;
  const verb = a.Installed ? "Update" : "Install";
  const steps = a.Steps?.length
    ? `<p>This runs build scripts and dependencies with your user permissions. Only continue if you trust the source. Compilers and platform libraries may also be required.</p><pre>${a.Steps.map(escapeText).join("\n")}</pre>${setupNote(a)}`
    : "<p>This downloads the web app into your local library. It runs in a separate browser tab.</p>";
  modal(
    verb + " " + a.Name + "?",
    `<p>Source · <a href="${project(a.ID)}/tree/${sha}" target="_blank" rel="noreferrer">vardirhq/${a.ID} @ ${sha.slice(0, 8)} ↗</a></p>${steps}
 ${a.Installed ? "<p>Close the app before updating. The previous version stays installed until the build succeeds.</p>" : ""}
 <div class="row"><button class="primary" data-confirm="${a.ID}" data-sha="${sha}">${a.Steps?.length ? "Build and " + verb.toLowerCase() : verb}</button><button class="secondary" data-close>Cancel</button></div>`,
  );
}
// Build tools missing from PATH that the center downloads into its library.
function setupNote(a) {
  if (!a.Setup?.length) return "";
  return (
    "<p>Not found on PATH, so the center first downloads " +
    a.Setup.map(escapeText).join(" and ") +
    " into its library. This does not change your system or PATH." +
    (a.Setup.some((s) => s.startsWith("Rust"))
      ? " Rust needs about 1 GiB and a C linker."
      : "") +
    "</p>"
  );
}
const selfID = "software-center";
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
async function watch() {
  while (job.Running) {
    busy = true;
    progress(job);
    await sleep(650);
    try {
      job = await api("job");
    } catch (e) {
      // The center stops serving as soon as its own update is installed.
      if (job.ID === selfID) return reconnect();
      throw e;
    }
  }
  const finished = job;
  if (finished.ID === selfID && !finished.Error) return reconnect();
  await refresh();
  progress(finished);
  if (finished.Error) failure(Error(finished.Error));
}
async function reconnect() {
  busy = true;
  note("Restarting Software Center…");
  const previous = version;
  let down = false;
  await sleep(800);
  // The new version answers on the same port. After a rollback the version is
  // unchanged, so a response after the old server went away also counts.
  for (let i = 0; i < 90; i++) {
    try {
      const data = await api("state");
      if (down || data.version !== previous) return location.reload();
    } catch {
      down = true;
    }
    await sleep(500);
  }
  busy = false;
  note(
    "Software Center was updated. If it opened in a new tab, you can close this one.",
  );
}
function centerDetails(r) {
  if (!r.Available)
    return modal(
      "Software Center is up to date",
      "<p>Version " +
        escapeText(r.Current) +
        ' is the latest release.</p><button class="secondary" data-close>Close</button>',
    );
  modal(
    "Update Software Center?",
    `<p>${escapeText(r.Current)} → <a href="${escapeText(r.URL)}" target="_blank" rel="noreferrer">${escapeText(r.Version)} ↗</a> · ${size(r.Size)}</p>${r.Notes ? "<pre>" + escapeText(r.Notes) + "</pre>" : ""}
 <p>The release archive is checked against its SHA256SUMS, then replaces this copy of the center and restarts it. Installed apps are not changed. Running local web apps stop during the restart.</p>
 <div class="row"><button class="primary" data-selfupdate="${escapeText(r.Version)}">Update and restart</button><button class="secondary" data-close>Not now</button></div>`,
  );
}
async function checkCenter(quiet) {
  if (version === "dev") {
    if (!quiet) throw Error("This is a development build. Pull and rebuild the source to update it.");
    return;
  }
  if (!quiet) modal("Software Center", '<p id="resolve">Checking for a new release…</p>');
  try {
    center = await api("selfcheck");
  } catch (e) {
    if (!quiet) throw e;
    return;
  }
  if (!quiet) {
    if ($("resolve")?.isConnected && dialog.open) centerDetails(center);
  } else if (center.Available)
    note(
      "Software Center " + center.Version + " is available.",
      false,
      '<button class="secondary" data-center>Review</button>',
    );
}
async function check() {
  if (checking || busy) return;
  checking = true;
  checked = false;
  render();
  let failures = [];
  const installed = apps.filter((a) => a.Installed);
  for (const [index, a] of installed.entries()) {
    note(
      "Checking " + a.Name + " · " + (index + 1) + " of " + installed.length,
    );
    try {
      a.Latest = await api("check", a.ID);
    } catch (e) {
      failures.push(a.Name + ": " + e.message);
    }
  }
  checking = false;
  checked = !failures.length;
  render();
  note(
    failures.length
      ? failures.join(" · ")
      : "Checked " + installed.length + " installed apps.",
    !!failures.length,
  );
  if (!failures.length) await checkCenter(true);
}
function navigate(next) {
  tab = next;
  $("search").value = "";
  $("category").value = "";
  render();
  if (tab === "Updates" && apps.some((a) => a.Installed) && !checked) check();
}
document.addEventListener("click", async (event) => {
  const button = event.target.closest("button");
  if (!button) return;
  const d = button.dataset;
  try {
    if (d.tab) navigate(d.tab);
    if (d.slide || d.index) {
      slide = d.slide
        ? (slide + Number(d.slide) + features.length) % features.length
        : Number(d.index);
      render();
    }
    if (d.close !== undefined) dialog.close();
    if (d.dismiss !== undefined) note();
    if (d.failure !== undefined) failure(Error(job.Error));
    if (d.info) details(find(d.info));
    if (d.action) await prepare(find(d.action));
    if (d.launch) await launch(find(d.launch));
    if (d.confirm) {
      const a = find(d.confirm);
      button.disabled = true;
      job = await api("install", a.ID, d.sha);
      dialog.close();
      checked = false;
      render();
      await watch();
    }
    if (d.center !== undefined) centerDetails(center);
    if (d.selfupdate) {
      button.disabled = true;
      job = await api("selfupdate", "", d.selfupdate);
      dialog.close();
      await watch();
    }
    if (d.remove) {
      const a = find(d.remove);
      modal(
        "Remove " + a.Name + "?",
        "<p>This deletes the managed installation (" +
          size(a.Installed.Size) +
          '), including anything saved inside it. Close the app first. Files and settings outside this folder stay in place.</p><div class="row"><button class="danger" data-delete="' +
          a.ID +
          '">Remove</button><button class="secondary" data-close>Cancel</button></div>',
      );
    }
    if (d.delete) {
      const a = find(d.delete);
      button.disabled = true;
      if (a.Admin) note("Waiting for administrator approval to remove " + a.Name + "…");
      await api("remove", a.ID, a.Installed.SHA);
      dialog.close();
      await refresh();
      note(a.Name + " removed");
    }
    if (button.id === "settings")
      modal(
        "Software Center",
        "<p>Vardir · " +
          escapeText(version) +
          " · " +
          platform(system) +
          "</p><p>Installations are managed for this user only.</p><code>" +
          escapeText(root) +
          '</code><p>Updates follow each project’s default branch on GitHub. Build tools and app dependencies are separate downloads.</p><p>Quitting also stops local web apps.</p>' +
          (system !== "linux"
            ? ""
            : selfInstalled
              ? "<p>In your app menu as Vardir Software Center.</p>"
              : '<p>Running from a downloaded copy. Add it to your app menu to open it without a terminal. This copies it to ~/.local/bin.</p><div class="row"><button class="secondary" id="installself">Add to app menu</button></div>') +
          '<div class="row">' +
          (version === "dev"
            ? "<p>Development build. Pull and rebuild the source to update it.</p>"
            : '<label class="check"><input type="checkbox" id="autocheck"' +
              (settings.AutoCheck ? " checked" : "") +
              "> Check for Software Center updates weekly</label>") +
          (version === "dev"
            ? ""
            : '<button class="primary" id="selfcheck">Check for updates</button>') +
          '<button class="secondary" id="quit">Quit Software Center</button></div>',
      );
    if (button.id === "installself") {
      button.disabled = true;
      await api("installself");
      selfInstalled = true;
      dialog.close();
      note(
        "Added Vardir Software Center to your app menu. Open it from there next time.",
      );
    }
    if (button.id === "selfcheck") {
      if (busy) throw Error("Wait for the current operation to finish.");
      await checkCenter(false);
    }
    if (button.id === "quit") {
      await api("quit");
      dialog.close();
      sessionStorage.clear();
      document.body.innerHTML =
        '<main class="empty"><h2>Software Center closed</h2>You can close this tab.</main>';
    }
  } catch (e) {
    failure(e);
  }
});
document.addEventListener("change", async (event) => {
  if (event.target.id !== "autocheck") return;
  try {
    settings = await api("autocheck", event.target.checked ? "on" : "off");
  } catch (e) {
    failure(e);
  }
});
const week = 7 * 24 * 3600 * 1000;
$("search").oninput = render;
$("category").onchange = render;
$("check").onclick = check;
document.onkeydown = (e) => {
  if (e.key === "/" && !dialog.open && document.activeElement !== $("search")) {
    e.preventDefault();
    $("search").focus();
  }
};
refresh()
  .then(() => {
    for (const category of [...new Set(apps.map((a) => a.Category))].sort())
      $("category").add(new Option(category, category));
    if (busy) watch().catch(failure);
    else if (job.Error) progress(job);
    else if (
      settings.AutoCheck &&
      !(Date.now() - Date.parse(settings.LastCheck) < week)
    )
      checkCenter(true);
  })
  .catch(failure);
